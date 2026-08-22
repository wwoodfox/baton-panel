package proxy

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

type commandRunner func(context.Context, string, ...string) ([]byte, error)

// CommandService adapts a small start/stop/status control script to the
// service interfaces used by the panel. It is used by the DD-WRT build where
// systemd is not available.
type CommandService struct {
	command string
	run     commandRunner
}

func NewCommandService(command string) *CommandService {
	return newCommandService(command, func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	})
}

func newCommandService(command string, run commandRunner) *CommandService {
	return &CommandService{command: strings.TrimSpace(command), run: run}
}

func (s *CommandService) Active(ctx context.Context, _ string) (bool, error) {
	if s.command == "" {
		return false, errors.New("代理控制脚本未配置")
	}
	output, err := s.run(ctx, s.command, "status")
	if err == nil {
		return true, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 3 {
		return false, nil
	}
	return false, commandError("查询代理控制脚本状态失败", output, err)
}

func (s *CommandService) SetEnabled(ctx context.Context, _ string, enabled bool) error {
	action := "stop"
	if enabled {
		action = "start"
	}
	return s.runAction(ctx, action)
}

func (s *CommandService) Restart(ctx context.Context, _ string) error {
	return s.runAction(ctx, "restart")
}

func (s *CommandService) runAction(ctx context.Context, action string) error {
	if s.command == "" {
		return errors.New("代理控制脚本未配置")
	}
	output, err := s.run(ctx, s.command, action)
	if err != nil {
		return commandError("执行代理控制脚本 "+action+" 失败", output, err)
	}
	return nil
}

func commandError(prefix string, output []byte, err error) error {
	message := strings.TrimSpace(string(output))
	if message == "" {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	return fmt.Errorf("%s: %s", prefix, message)
}
