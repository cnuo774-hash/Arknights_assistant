// Command update-kb refreshes the operator snapshot shipped with the app.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"github.com/cnuo774-hash/Arknights_assistant/internal/knowledge"
	"github.com/cnuo774-hash/Arknights_assistant/internal/storage"
)

func main() {
	revision := flag.String("revision", "", "固定到完整的上游 Git 提交 ID，留空使用最新国服版本")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	raw, err := knowledge.Build(ctx, *revision)
	if err != nil {
		log.Fatal(err)
	}
	path := filepath.Join("data", knowledge.Filename)
	if err := storage.WriteFile(path, raw); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("已更新 %s (%d bytes)\n", path, len(raw))
}
