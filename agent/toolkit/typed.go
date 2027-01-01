package toolkit

// 文件职责：把强类型执行函数适配到盒子工具表与 Harness。
// 使用：每项工具在装配时绑定依赖和函数，每次调用独立解码。边界：不感知权限域、服务类型或持久化方式。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"DysonSphereBox/agent/harness"
)

// Handler 职责：描述工具表的调用签名。使用：生成器校验领域适配器。边界：不传递凭据或运行期对象。
type Handler = func(context.Context, json.RawMessage) (any, error)

// AdaptOptions 职责：控制业务守卫与输入校验的先后顺序。使用：普通依赖使用 Guard。边界：守卫只能拒绝，不授予内核权限。
type AdaptOptions struct {
	BeforeDecode func() error // 写入工具先核对宿主授权，不向未授权调用透露参数信息。
	Guard        func() error // 严格解码之后、业务校验之前运行。
	Ready        func() error // 需优先报告参数错误的依赖在校验后检查。
}

// Require 职责：封装装配时已确定的依赖可用性。使用：供 Guard 或 Ready 检查服务指针。边界：动态权限必须每次单独核验。
func Require(ready bool, message string) func() error {
	if ready {
		return nil
	}
	err := errors.New(message)
	return func() error { return err }
}

// Authorized 职责：构造默认拒绝的操作守卫。使用：写入适配器在解码前复核动态授权。边界：未注入授权回调时绝不放行。
func Authorized(check func() error) func() error {
	if check == nil {
		return Require(false, "未配置工具授权")
	}
	return check
}

// Adapt 职责：绑定严格参数、归一化、执行和结果裁剪。使用：盒子领域注册时调用。边界：保留原始错误与任务句柄，不对结果二次编码。
func Adapt[In, Out any](opts AdaptOptions, validate func(*In) error, run func(context.Context, In) (Out, error), project func(Out) any) Handler {
	return func(ctx context.Context, args json.RawMessage) (any, error) {
		return invoke(ctx, args, opts, validate, run, project)
	}
}

// AdaptEmpty 职责：适配无参工具。使用：直接绑定的只读查询和无参操作。边界：仅接受空对象，不能夹带字段。
func AdaptEmpty[Out any](opts AdaptOptions, run func(context.Context) (Out, error), project func(Out) any) Handler {
	return Adapt(opts, nil, func(ctx context.Context, _ struct{}) (Out, error) { return run(ctx) }, project)
}

// TypedHandler 职责：将强类型工具接入插件总线。使用：保留请求身份与既有校验签名。边界：不向盒子业务函数泄露 Harness 请求。
func TypedHandler[In, Out any](validate func(In) error, run func(context.Context, harness.InvokeRequest, In) (Out, error), summary func(Out) any) harness.InvokeFunc {
	var check func(*In) error
	if validate != nil {
		check = func(v *In) error { return validate(*v) }
	}
	return func(ctx context.Context, q harness.InvokeRequest) (any, error) {
		return invoke(ctx, q.Arguments, AdaptOptions{}, check, func(ctx context.Context, v In) (Out, error) { return run(ctx, q, v) }, summary)
	}
}

// invoke 职责：为两种入口执行同一条调用链。使用：输入只在本次调用中可变。边界：取消或校验失败不执行，已成功的结果不因迟到的取消丢失。
// 逻辑流：取消检查、前置授权、单对象解码、守卫、归一化、依赖复核、执行和可选投影。
func invoke[In, Out any](ctx context.Context, args json.RawMessage, opts AdaptOptions, validate func(*In) error, run func(context.Context, In) (Out, error), project func(Out) any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.BeforeDecode != nil {
		if err := opts.BeforeDecode(); err != nil {
			return nil, err
		}
	}
	raw := bytes.TrimSpace(args)
	if len(raw) == 0 || raw[0] != '{' {
		return nil, errors.New("工具参数必须是单个 JSON 对象")
	}
	var input In
	if err := Decode(raw, &input); err != nil {
		return nil, err
	}
	if opts.Guard != nil {
		if err := opts.Guard(); err != nil {
			return nil, err
		}
	}
	if validate != nil {
		if err := validate(&input); err != nil {
			return nil, err
		}
	}
	if opts.Ready != nil {
		if err := opts.Ready(); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out, err := run(ctx, input)
	if err != nil {
		return nil, err
	}
	if project != nil {
		return project(out), nil
	}
	return out, nil
}
