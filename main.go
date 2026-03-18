package main

import (
	"log"

	"elderly-care-platform/internal/platform"
)

func main() {
	cfg := platform.LoadConfig()

	store, err := platform.NewRepository(cfg)
	if err != nil {
		log.Fatalf("初始化数据存储失败: %v", err)
	}

	publicServer := platform.NewPublicServer(store, cfg)
	adminServer := platform.NewAdminServer(store, cfg)

	publicAddr := cfg.ServerAddr
	if publicAddr == "" {
		publicAddr = ":8080"
	}
	adminAddr := cfg.AdminAddr
	if adminAddr == "" {
		adminAddr = ":9000"
	}

	errCh := make(chan error, 2)
	go func() {
		log.Printf("公共端已启动: http://localhost%s", publicAddr)
		errCh <- publicServer.Engine().Run(publicAddr)
	}()
	go func() {
		log.Printf("管理员端已启动: http://localhost%s", adminAddr)
		errCh <- adminServer.Engine().Run(adminAddr)
	}()

	if err := <-errCh; err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}
