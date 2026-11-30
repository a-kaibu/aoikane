package synthesis

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"sync"
)

// RenderMany preserves sentence boundaries and output ordering. Sentences are
// independent model executions over immutable graphs, each owning its own
// buffers, so up to sentenceParallelism() of them run at once: one sentence's
// acoustic model (which uses a fixed six-way partition) overlaps another
// sentence's vocoder. Every sentence keeps its own numerical profile, so the
// PCM is identical to sequential rendering.
func (e *Engine) RenderMany(ctx context.Context, inputs []Input) ([][]byte, error) {
	parts := make([][]byte, len(inputs))
	workers := min(sentenceParallelism(), len(inputs))
	if workers < 2 {
		for i, in := range inputs {
			part, err := e.Render(ctx, in)
			if err != nil {
				return nil, err
			}
			parts[i] = part
		}
		return parts, nil
	}
	errs := make([]error, len(inputs))
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := worker; i < len(inputs); i += workers {
				parts[i], errs[i] = e.Render(ctx, inputs[i])
			}
		}(worker)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return parts, nil
}

// sentenceParallelism is 2 by default. Browsers use 2 only when worker
// inference is available, since WebAssembly otherwise runs on one thread. AOIKANE_SENTENCE_WORKERS overrides it natively
// (1 restores strictly sequential rendering).
func sentenceParallelism() int {
	if s := os.Getenv("AOIKANE_SENTENCE_WORKERS"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 1 {
			return min(n, 8)
		}
	}
	if runtime.GOOS == "js" && browserVocoderParallelism() < 2 {
		return 1
	}
	return 2
}
