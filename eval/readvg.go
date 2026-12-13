//go:build ignore

// Bridge Smelt to the same Go tool used by Woca, using only the demo snapshot.
package main

import (
	"context"
	"fmt"
	"log"
	"sync/atomic"

	scvsdk "github.com/projanvil/scv/internal/core/sdk"
	"github.com/projanvil/vectra"
)

func main() {
	graph, err := vectra.LoadFile("internal/core/query/testdata/demo.vg")
	if err != nil {
		log.Fatal(err)
	}
	tool, err := scvsdk.ReadVGTool(graph, new(atomic.Bool))
	if err != nil {
		log.Fatal(err)
	}
	result, err := tool.Invoke(context.Background(), map[string]any{})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Print(result.Content)
}
