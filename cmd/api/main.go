package main

import (
	"fmt"

	"github.com/CxyDDUp/KnowFlow/internal/reaction"
)

func main() {
	current := reaction.State{}

	fmt.Printf("初始状态：%+v\n", current)

	current.Version = 1
	current.Liked = true

	fmt.Printf("更新后的状态：%+v\n", current)

	current.Version = 2
	current.Liked = false

	fmt.Printf("再次更新后的状态：%+v\n", current)

	fmt.Printf("变量类型: %T\n", current)
}
