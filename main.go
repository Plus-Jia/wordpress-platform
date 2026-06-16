package main

import (
	"time"

	"wordpress-platform/internal/api"
	"wordpress-platform/internal/config"
)

func main() {
	// 保持和前面阶段一致的本地时区，避免后续写日志或生成日期时出现偏移。
	time.Local = time.FixedZone("Asia/Tokyo", 9*60*60)

	cfg := config.Load()
	r := api.NewRouter()

	r.Run(cfg.ListenAddr())
}
