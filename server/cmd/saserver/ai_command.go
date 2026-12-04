package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"time"
)

func runAICommand(command string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	timeout := 30 * time.Second
	if command == "--ai-login" {
		timeout = 10 * time.Minute
	}
	if command != "--ai-eval" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	switch command {
	case "--ai-login":
		session, err := aiSession()
		if err != nil {
			return err
		}
		if err := session.Login(ctx, func(link string) {
			fmt.Println("在同一台电脑的浏览器里打开「使用 ChatGPT 继续」链接。")
			fmt.Println(link)
		}); err != nil {
			return err
		}
		fmt.Println("ChatGPT 订阅授权已验证并保存在本机。可运行 --ai-models 查看模型。")
	case "--ai-models":
		session, err := aiSession()
		if err != nil {
			return err
		}
		models, err := session.Models(ctx)
		if err != nil {
			return err
		}
		for _, model := range models {
			fmt.Println(model)
		}
	case "--ai-probe":
		provider, err := readAIProvider()
		if err != nil {
			return err
		}
		if provider == nil {
			return errors.New("set STONEAGE_AI_MODEL before running the probe")
		}
		reply, err := provider.Reply(ctx, "你正在验证游戏模型连接。请用一句简短中文打招呼。", "你好")
		if err != nil {
			return err
		}
		if reply == "" {
			return errors.New("model returned an empty reply")
		}
		fmt.Println(reply)
	case "--ai-eval":
		provider, err := readAIProvider()
		if err != nil {
			return err
		}
		if provider == nil {
			return errors.New("configure an AI provider before running the comparison")
		}
		return runAIEval(ctx, provider, os.Stdout)
	}
	return nil
}
