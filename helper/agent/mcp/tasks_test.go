package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type hostTaskTestStore struct {
	mu          sync.Mutex
	tasks       map[string]TaskDetailed
	owners      map[string]string
	notices     chan TaskDetailed
	getCount    int
	cancelCount int
	updateCount int
}

func newHostTaskTestStore() *hostTaskTestStore {
	return &hostTaskTestStore{
		tasks:   make(map[string]TaskDetailed),
		owners:  make(map[string]string),
		notices: make(chan TaskDetailed, 16),
	}
}

func (s *hostTaskTestStore) handlers() TaskHandlers {
	return TaskHandlers{
		Get: func(_ context.Context, ownerMCPID, taskID string) (TaskDetailed, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.getCount++
			task, ok := s.tasks[taskID]
			if !ok || s.owners[taskID] == "" || s.owners[taskID] != ownerMCPID {
				return TaskDetailed{}, ErrTaskNotFound
			}
			return task, nil
		},
		Update: func(_ context.Context, ownerMCPID, taskID string, _ map[string]any) error {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.updateCount++
			if _, ok := s.tasks[taskID]; !ok || s.owners[taskID] != ownerMCPID {
				return ErrTaskNotFound
			}
			return nil
		},
		Cancel: func(_ context.Context, ownerMCPID, taskID string) error {
			s.mu.Lock()
			defer s.mu.Unlock()
			task, ok := s.tasks[taskID]
			if !ok || s.owners[taskID] != ownerMCPID {
				return ErrTaskNotFound
			}
			s.cancelCount++
			task.Status = TaskCancelled
			task.StatusMessage = "已取消"
			s.tasks[taskID] = task
			return nil
		},
		CanSubscribe: func(_ context.Context, ownerMCPID, taskID string) bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.owners[taskID] != "" && s.owners[taskID] == ownerMCPID
		},
		OnNotification: func(_ context.Context, task TaskDetailed) {
			s.notices <- task
		},
	}
}

func (s *hostTaskTestStore) create(taskID string, ownerMCPID string) TaskDetailed {
	now := time.Now().UnixMilli()
	ttl := int64(60000)
	task := TaskDetailed{
		TaskID:         taskID,
		Status:         TaskWorking,
		StatusMessage:  "已创建",
		CreatedAt:      now,
		LastUpdatedAt:  now,
		TTLMs:          &ttl,
		PollIntervalMs: 2000,
	}
	s.mu.Lock()
	s.tasks[taskID] = task
	s.owners[taskID] = ownerMCPID
	s.mu.Unlock()
	return task
}

func (s *hostTaskTestStore) put(task TaskDetailed) {
	s.mu.Lock()
	s.tasks[task.TaskID] = task
	s.mu.Unlock()
}

func TestHostTasksExtensionNotificationAndFallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store := newHostTaskTestStore()
	ttl := int64(60000)
	specs := []ToolSpec{{
		Name:        "start_task",
		Description: "start",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Handler: func(callCtx context.Context, _ json.RawMessage) (any, error) {
			owner := TaskOwnerIDFromContext(callCtx)
			if owner == "" {
				return nil, errors.New("missing task owner id")
			}
			sessionID := AgentSessionIDFromContext(callCtx)
			if sessionID != "chat-1" {
				return nil, errors.New("missing chat session id: " + sessionID)
			}
			task := store.create("task-1", owner)
			return TaskResult{
				Task:     task,
				Fallback: map[string]any{"taskId": task.TaskID, "status": "queued"},
			}, nil
		},
	}}
	host, err := NewHost(ctx, "test", specs, HostOptions{TasksEnabled: true, Tasks: store.handlers()})
	if err != nil {
		t.Fatalf("NewHost: %v", err)
	}
	defer host.Close()

	text, isError, err := host.Call(WithAgentSessionID(ctx, "chat-1"), "start_task", nil)
	if err != nil || isError {
		t.Fatalf("start_task: isError=%v err=%v", isError, err)
	}
	if !strings.Contains(text, `"resultType":"task"`) || !strings.Contains(text, `"taskId":"task-1"`) {
		t.Fatalf("unexpected task handle result: %s", text)
	}

	// Watcher calls tasks/get after subscription ack; wait for it before sending terminal notification.
	deadline := time.Now().Add(3 * time.Second)
	for {
		store.mu.Lock()
		got := store.getCount
		store.mu.Unlock()
		if got > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for task subscription reconciliation")
		}
		time.Sleep(10 * time.Millisecond)
	}

	completed := TaskDetailed{
		TaskID:         "task-1",
		Status:         TaskCompleted,
		StatusMessage:  "已完成",
		CreatedAt:      time.Now().UnixMilli(),
		LastUpdatedAt:  time.Now().UnixMilli(),
		TTLMs:          &ttl,
		PollIntervalMs: 2000,
		ResultText:     `{"taskId":"task-1","saved":true}`,
	}
	store.put(completed)
	if err := host.NotifyTask(ctx, "task-1", completed); err != nil {
		t.Fatalf("NotifyTask: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for {
		select {
		case notice := <-store.notices:
			if notice.Status != TaskCompleted {
				continue
			}
			if notice.TaskID != "task-1" || notice.ResultText == "" || !strings.Contains(notice.ResultText, `"saved":true`) {
				t.Fatalf("unexpected terminal notice: %+v", notice)
			}
			goto terminalReceived
		case <-ctx.Done():
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for terminal notification")
			}
		}
	}
terminalReceived:

	// Unknown task returns -32602 through the client session.
	_, err = host.session.GetTask(ctx, &sdk.GetTaskParams{TaskID: "missing"})
	var wireErr *jsonrpc.Error
	if !errors.As(err, &wireErr) || wireErr.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("GetTask(missing) error = %v, want -32602", err)
	}

	// Cancel existing task is acknowledged and invokes the handler.
	cancelResult, err := host.session.CancelTask(ctx, &sdk.CancelTaskParams{TaskID: "task-1"})
	if err != nil || cancelResult == nil {
		t.Fatalf("CancelTask: result=%+v err=%v", cancelResult, err)
	}
	store.mu.Lock()
	cancels := store.cancelCount
	store.mu.Unlock()
	if cancels == 0 {
		t.Fatal("CancelTask did not invoke handler")
	}

	// Fallback Host keeps the legacy tool result shape when Tasks are disabled.
	fallbackHost, err := NewHost(ctx, "test", specs, HostOptions{TasksEnabled: false})
	if err != nil {
		t.Fatalf("NewHost fallback: %v", err)
	}
	defer fallbackHost.Close()
	fallbackText, isError, err := fallbackHost.Call(WithAgentSessionID(ctx, "chat-1"), "start_task", nil)
	if err != nil || isError {
		t.Fatalf("fallback start_task: isError=%v err=%v", isError, err)
	}
	if strings.Contains(fallbackText, `"resultType":"task"`) || !strings.Contains(fallbackText, `"status":"queued"`) {
		t.Fatalf("unexpected fallback result: %s", fallbackText)
	}
}

func TestHostTaskOwnershipRejectsOtherTasks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	store := newHostTaskTestStore()
	store.create("other-task", "some-other-mcp-session")
	host, err := NewHost(ctx, "test", nil, HostOptions{TasksEnabled: true, Tasks: store.handlers()})
	if err != nil {
		t.Fatalf("NewHost: %v", err)
	}
	defer host.Close()
	_, err = host.session.GetTask(ctx, &sdk.GetTaskParams{TaskID: "other-task"})
	var wireErr *jsonrpc.Error
	if !errors.As(err, &wireErr) || wireErr.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("GetTask(other-task) error = %v, want -32602", err)
	}
}
