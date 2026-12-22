// Copyright 2025 The Go MCP SDK Authors. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

type taskTestStore struct {
	mu    sync.Mutex
	tasks map[string]DetailedTask
}

func newTaskTestStore(tasks ...DetailedTask) *taskTestStore {
	s := &taskTestStore{tasks: make(map[string]DetailedTask)}
	for _, task := range tasks {
		s.tasks[task.TaskID] = task
	}
	return s
}

func (s *taskTestStore) get(taskID string) (DetailedTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[taskID]
	return task, ok
}

func (s *taskTestStore) put(task DetailedTask) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[task.TaskID] = task
}

func newTaskTestServer(store *taskTestStore, filter func(context.Context, *ServerSession, string) bool) *Server {
	opts := &ServerOptions{
		TasksEnabled:           true,
		TaskSubscriptionFilter: filter,
		GetTaskHandler: func(_ context.Context, req *GetTaskRequest) (*GetTaskResult, error) {
			task, ok := store.get(req.Params.TaskID)
			if !ok {
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Failed to retrieve task: Task not found"}
			}
			return &GetTaskResult{DetailedTask: task}, nil
		},
		UpdateTaskHandler: func(_ context.Context, req *UpdateTaskRequest) (*UpdateTaskResult, error) {
			if _, ok := store.get(req.Params.TaskID); !ok {
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Failed to update task: Task not found"}
			}
			return &UpdateTaskResult{}, nil
		},
		CancelTaskHandler: func(_ context.Context, req *CancelTaskRequest) (*CancelTaskResult, error) {
			task, ok := store.get(req.Params.TaskID)
			if !ok {
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Failed to cancel task: Task not found"}
			}
			if task.Status == TaskStatusWorking || task.Status == TaskStatusInputRequired {
				task.Status = TaskStatusCancelled
				store.put(task)
			}
			return &CancelTaskResult{}, nil
		},
	}
	return NewServer(&Implementation{Name: "task-test-server", Version: "1.0"}, opts)
}

func connectTaskTest(t *testing.T, server *Server, clientOpts *ClientOptions) (*ServerSession, *ClientSession, *Client) {
	t.Helper()
	ctx := context.Background()
	clientTransport, serverTransport := NewInMemoryTransports()
	ss, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server.Connect: %v", err)
	}
	client := NewClient(&Implementation{Name: "task-test-client", Version: "1.0"}, clientOpts)
	cs, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		_ = ss.Close()
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		_ = ss.Close()
	})
	return ss, cs, client
}

func requireRPCErrorCode(t *testing.T, err error, code int64) *jsonrpc.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error with code %d, got nil", code)
	}
	var werr *jsonrpc.Error
	if !errors.As(err, &werr) {
		t.Fatalf("expected *jsonrpc.Error, got %T: %v", err, err)
	}
	if werr.Code != code {
		t.Fatalf("error code = %d, want %d (message %q)", werr.Code, code, werr.Message)
	}
	return werr
}

func requireMissingTasksExtension(t *testing.T, err error) {
	t.Helper()
	werr := requireRPCErrorCode(t, err, CodeMissingRequiredClientCapabilities)
	var data struct {
		RequiredCapabilities struct {
			Extensions map[string]json.RawMessage `json:"extensions"`
		} `json:"requiredCapabilities"`
	}
	if err := json.Unmarshal(werr.Data, &data); err != nil {
		t.Fatalf("invalid error data %s: %v", werr.Data, err)
	}
	if _, ok := data.RequiredCapabilities.Extensions[TasksExtension]; !ok {
		t.Fatalf("requiredCapabilities.extensions missing %q: %s", TasksExtension, werr.Data)
	}
}

func taskTTL(t *testing.T, v int64) *int64 {
	t.Helper()
	return &v
}

func TestTasksExtensionCallToolAndLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	store := newTaskTestStore()
	server := newTaskTestServer(store, nil)
	server.AddTool(&Tool{Name: "start_task", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *CallToolRequest) (*CallToolResult, error) {
		return &CallToolResult{TaskResult: &CreateTaskResult{Task: Task{
			TaskID:         "task-1",
			Status:         TaskStatusWorking,
			StatusMessage:  "已创建任务",
			CreatedAt:      "2026-12-22T00:00:00Z",
			LastUpdatedAt:  "2026-12-22T00:00:00Z",
			TTLMs:          taskTTL(t, 1800000),
			PollIntervalMs: 2000,
		}}}, nil
	})
	server.AddTool(&Tool{Name: "plain", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *CallToolRequest) (*CallToolResult, error) {
		return &CallToolResult{Content: []Content{&TextContent{Text: "ok"}}}, nil
	})
	store.put(DetailedTask{
		Task: Task{
			TaskID:         "task-1",
			Status:         TaskStatusCompleted,
			StatusMessage:  "done",
			CreatedAt:      "2026-12-22T00:00:00Z",
			LastUpdatedAt:  "2026-12-22T00:01:00Z",
			TTLMs:          taskTTL(t, 1800000),
			PollIntervalMs: 2000,
		},
		Result: &CallToolResult{Content: []Content{&TextContent{Text: `{"summary":"ok"}`}}},
	})

	_, cs, _ := connectTaskTest(t, server, &ClientOptions{TasksEnabled: true})
	if caps := cs.InitializeResult().Capabilities; caps == nil || caps.Extensions[TasksExtension] == nil {
		// The extension value is a map[string]any; a present empty object is non-nil.
		if caps == nil {
			t.Fatalf("client did not receive server capabilities")
		}
		if _, ok := caps.Extensions[TasksExtension]; !ok {
			t.Fatalf("server capabilities did not advertise %q: %#v", TasksExtension, caps.Extensions)
		}
	}

	res, err := cs.CallTool(ctx, &CallToolParams{Name: "start_task", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("CallTool(start_task): %v", err)
	}
	if !res.IsTaskResult() || res.TaskResult == nil {
		t.Fatalf("CallTool(start_task) did not decode a CreateTaskResult: %+v", res)
	}
	tr := res.TaskResult
	if tr.TaskID != "task-1" || tr.Status != TaskStatusWorking || tr.PollIntervalMs != 2000 || tr.TTLMs == nil || *tr.TTLMs != 1800000 {
		t.Fatalf("unexpected task result: %+v", tr)
	}

	plain, err := cs.CallTool(ctx, &CallToolParams{Name: "plain", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("CallTool(plain): %v", err)
	}
	if plain.IsTaskResult() || len(plain.Content) != 1 || plain.Content[0].(*TextContent).Text != "ok" {
		t.Fatalf("unexpected plain result: %+v", plain)
	}

	getRes, err := cs.GetTask(ctx, &GetTaskParams{TaskID: "task-1"})
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if getRes.ResultType != resultTypeComplete {
		t.Fatalf("tasks/get resultType = %q, want %q", getRes.ResultType, resultTypeComplete)
	}
	if getRes.TaskID != "task-1" || getRes.Status != TaskStatusCompleted || getRes.Result == nil || len(getRes.Result.Content) != 1 {
		t.Fatalf("unexpected tasks/get result: %+v", getRes)
	}

	updateRes, err := cs.UpdateTask(ctx, &UpdateTaskParams{TaskID: "task-1"})
	if err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	if updateRes == nil || updateRes.ResultType != resultTypeComplete {
		t.Fatalf("unexpected tasks/update result: %+v", updateRes)
	}

	cancelRes, err := cs.CancelTask(ctx, &CancelTaskParams{TaskID: "task-1"})
	if err != nil {
		t.Fatalf("CancelTask: %v", err)
	}
	if cancelRes == nil || cancelRes.ResultType != resultTypeComplete {
		t.Fatalf("unexpected tasks/cancel result: %+v", cancelRes)
	}

	_, err = cs.GetTask(ctx, &GetTaskParams{TaskID: "missing"})
	requireRPCErrorCode(t, err, jsonrpc.CodeInvalidParams)

	// A client that does not declare the tasks extension must not receive a
	// CreateTaskResult or use tasks methods.
	_, legacy, _ := connectTaskTest(t, server, &ClientOptions{Capabilities: &ClientCapabilities{}})
	_, err = legacy.CallTool(ctx, &CallToolParams{Name: "start_task", Arguments: map[string]any{}})
	requireMissingTasksExtension(t, err)
	_, err = legacy.GetTask(ctx, &GetTaskParams{TaskID: "task-1"})
	requireMissingTasksExtension(t, err)
	plain, err = legacy.CallTool(ctx, &CallToolParams{Name: "plain", Arguments: map[string]any{}})
	if err != nil || plain.IsTaskResult() {
		t.Fatalf("legacy plain call: res=%+v err=%v", plain, err)
	}
}

func TestTasksListenSubscriptionsAndNotifications(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	filter := func(_ context.Context, session *ServerSession, taskID string) bool {
		return session != nil && taskID == "task-a"
	}
	server := newTaskTestServer(newTaskTestStore(), filter)
	notifications := make(chan *TaskStatusNotificationRequest, 8)
	acks := make(chan *SubscriptionsAcknowledgedNotification, 8)
	ss, cs, client := connectTaskTest(t, server, &ClientOptions{
		TaskStatusNotificationHandler: func(_ context.Context, req *TaskStatusNotificationRequest) {
			notifications <- req
		},
		SubscriptionsAcknowledgedHandler: func(_ context.Context, req *SubscriptionsAcknowledgedNotification) {
			acks <- req
		},
	})

	var mu sync.Mutex
	var receivedMethods []string
	client.AddReceivingMiddleware(func(next MethodHandler) MethodHandler {
		return func(ctx context.Context, method string, req Request) (Result, error) {
			mu.Lock()
			receivedMethods = append(receivedMethods, method)
			mu.Unlock()
			return next(ctx, method, req)
		}
	})

	listenCtx, stopListen := context.WithCancel(ctx)
	errCh := make(chan error, 1)
	go func() {
		errCh <- cs.SubscribeTaskStatus(listenCtx, "task-a", "task-b", "task-a", "")
	}()

	var ack *SubscriptionsAcknowledgedNotification
	select {
	case ack = <-acks:
	case <-ctx.Done():
		t.Fatal("timed out waiting for subscriptions/acknowledged")
	}
	if !slices.Equal(ack.Params.Notifications.TaskIDs, []string{"task-a"}) {
		t.Fatalf("acknowledged taskIds = %v, want [task-a]", ack.Params.Notifications.TaskIDs)
	}
	ackSubID := fmt.Sprint(ack.Params.GetMeta()[MetaKeySubscriptionID])
	if ackSubID == "" || ackSubID == "<nil>" {
		t.Fatalf("acknowledged notification missing subscription ID: %#v", ack.Params.GetMeta())
	}

	taskA := &DetailedTask{Task: Task{
		TaskID:         "task-a",
		Status:         TaskStatusWorking,
		StatusMessage:  "生成中",
		CreatedAt:      "2026-12-22T00:00:00Z",
		LastUpdatedAt:  "2026-12-22T00:00:01Z",
		TTLMs:          taskTTL(t, 60000),
		PollIntervalMs: 2000,
	}}
	if err := ss.NotifyTask(ctx, "task-a", taskA); err != nil {
		t.Fatalf("NotifyTask(working): %v", err)
	}
	select {
	case n := <-notifications:
		if n.Params.TaskID != "task-a" || n.Params.Status != TaskStatusWorking || n.Params.StatusMessage != "生成中" {
			t.Fatalf("unexpected working notification: %+v", n.Params)
		}
		if got := fmt.Sprint(n.Params.GetMeta()[MetaKeySubscriptionID]); got != ackSubID {
			t.Fatalf("notification subscription ID = %v, want %q", got, ackSubID)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for working notification")
	}

	terminal := &DetailedTask{
		Task: Task{
			TaskID:         "task-a",
			Status:         TaskStatusCompleted,
			StatusMessage:  "done",
			CreatedAt:      "2026-12-22T00:00:00Z",
			LastUpdatedAt:  "2026-12-22T00:05:00Z",
			TTLMs:          taskTTL(t, 60000),
			PollIntervalMs: 2000,
		},
		Result: &CallToolResult{Content: []Content{&TextContent{Text: `{"summary":"ok"}`}}},
	}
	if err := ss.NotifyTask(ctx, "task-a", terminal); err != nil {
		t.Fatalf("NotifyTask(completed): %v", err)
	}
	select {
	case n := <-notifications:
		if n.Params.Status != TaskStatusCompleted || n.Params.Result == nil {
			t.Fatalf("unexpected terminal notification: %+v", n.Params)
		}
		if len(n.Params.Result.Content) != 1 || n.Params.Result.Content[0].(*TextContent).Text != `{"summary":"ok"}` {
			t.Fatalf("unexpected terminal result: %+v", n.Params.Result)
		}
		if got := fmt.Sprint(n.Params.GetMeta()[MetaKeySubscriptionID]); got != ackSubID {
			t.Fatalf("terminal notification subscription ID = %v, want %q", got, ackSubID)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for terminal notification")
	}

	if err := ss.NotifyTask(ctx, "task-b", &DetailedTask{Task: Task{TaskID: "task-b", Status: TaskStatusWorking}}); err != nil {
		t.Fatalf("NotifyTask(unsubscribed): %v", err)
	}
	select {
	case n := <-notifications:
		t.Fatalf("received notification for a task filtered from the subscription: %+v", n.Params)
	case <-time.After(100 * time.Millisecond):
	}

	stopListen()
	select {
	case <-errCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for listen goroutine to exit")
	}

	mu.Lock()
	methods := slices.Clone(receivedMethods)
	mu.Unlock()
	for _, method := range methods {
		if method == notificationProgress || method == notificationLoggingMessage {
			t.Fatalf("task listen stream received forbidden notification %q (methods: %v)", method, methods)
		}
	}
	if !slices.Contains(methods, notificationTasks) || !slices.Contains(methods, notificationSubscriptionsAck) {
		t.Fatalf("expected tasks notifications on stream, got methods %v", methods)
	}
}

func TestTasksListenRequiresClientCapability(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	server := newTaskTestServer(newTaskTestStore(), nil)
	_, cs, _ := connectTaskTest(t, server, &ClientOptions{Capabilities: &ClientCapabilities{}})
	err := cs.SubscriptionsListen(ctx, &SubscriptionsListenParams{
		Notifications: &NotificationSubscriptions{TaskIDs: []string{"task-a"}},
	})
	requireMissingTasksExtension(t, err)
}

func TestTasksWireShapes(t *testing.T) {
	ttl := int64(60000)
	task := Task{
		TaskID:         "task-1",
		Status:         TaskStatusWorking,
		StatusMessage:  "working",
		CreatedAt:      "2026-12-22T00:00:00Z",
		LastUpdatedAt:  "2026-12-22T00:00:01Z",
		TTLMs:          &ttl,
		PollIntervalMs: 2000,
	}
	raw, err := json.Marshal(&CreateTaskResult{Task: task})
	if err != nil {
		t.Fatalf("marshal CreateTaskResult: %v", err)
	}
	var created map[string]any
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("unmarshal CreateTaskResult: %v", err)
	}
	if created["resultType"] != "task" || created["taskId"] != "task-1" || created["ttlMs"].(float64) != 60000 {
		t.Fatalf("unexpected CreateTaskResult JSON: %s", raw)
	}

	callRaw, err := json.Marshal(&CallToolResult{TaskResult: &CreateTaskResult{Task: task}})
	if err != nil {
		t.Fatalf("marshal CallToolResult task: %v", err)
	}
	var call map[string]any
	if err := json.Unmarshal(callRaw, &call); err != nil {
		t.Fatalf("unmarshal CallToolResult task: %v", err)
	}
	if call["resultType"] != "task" || call["taskId"] != "task-1" {
		t.Fatalf("unexpected CallToolResult task JSON: %s", callRaw)
	}
	if _, nested := call["taskResult"]; nested {
		t.Fatalf("taskResult must not be nested in JSON: %s", callRaw)
	}

	nilTTL, err := json.Marshal(Task{TaskID: "t", Status: TaskStatusWorking, TTLMs: nil})
	if err != nil {
		t.Fatalf("marshal Task nil ttl: %v", err)
	}
	var nilMap map[string]any
	if err := json.Unmarshal(nilTTL, &nilMap); err != nil {
		t.Fatalf("unmarshal Task nil ttl: %v", err)
	}
	if v, ok := nilMap["ttlMs"]; !ok || v != nil {
		t.Fatalf("ttlMs must marshal as explicit null: %s", nilTTL)
	}

	notification := &TaskStatusNotificationParams{
		Meta: Meta{MetaKeySubscriptionID: "1"},
		DetailedTask: DetailedTask{
			Task:   task,
			Result: &CallToolResult{Content: []Content{&TextContent{Text: "done"}}},
		},
	}
	notifRaw, err := json.Marshal(notification)
	if err != nil {
		t.Fatalf("marshal TaskStatusNotificationParams: %v", err)
	}
	var decoded TaskStatusNotificationParams
	if err := json.Unmarshal(notifRaw, &decoded); err != nil {
		t.Fatalf("unmarshal TaskStatusNotificationParams: %v", err)
	}
	if decoded.GetMeta()[MetaKeySubscriptionID] != "1" || decoded.TaskID != "task-1" || decoded.Result == nil {
		t.Fatalf("unexpected notification JSON round trip: %s", notifRaw)
	}
}
