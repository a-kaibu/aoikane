package synthesis

import (
	"os"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/a-kaibu/aoikane/internal/onnx"
)

// Every Render holds the intermediates of a full FeatNet and vocoder run
// (several hundred MB with many cores), so concurrent requests multiply peak
// memory. renderSlots bounds sentence renders across the whole process;
// extra sentences wait, which costs little because each render already
// uses every core. AOIKANE_MAX_RENDERS overrides the default of 2.
var renderSlots = make(chan struct{}, maxRenders())

func maxRenders() int {
	if s := os.Getenv("AOIKANE_MAX_RENDERS"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 1 {
			return min(n, 8)
		}
	}
	return 2
}

// idleRelease returns pooled buffers and freed heap to the OS once no render
// has run for idleReleaseDelay, so an idle server keeps only its models.
const idleReleaseDelay = 10 * time.Second

var idle struct {
	sync.Mutex
	active int
	timer  *time.Timer
}

func acquireRender() {
	renderSlots <- struct{}{}
	idle.Lock()
	idle.active++
	if idle.timer != nil {
		idle.timer.Stop()
	}
	idle.Unlock()
}

func releaseRender() {
	idle.Lock()
	idle.active--
	if idle.active == 0 {
		if idle.timer == nil {
			idle.timer = time.AfterFunc(idleReleaseDelay, releaseIdleMemory)
		} else {
			idle.timer.Reset(idleReleaseDelay)
		}
	}
	idle.Unlock()
	<-renderSlots
}

func releaseIdleMemory() {
	idle.Lock()
	busy := idle.active > 0
	idle.Unlock()
	if busy {
		return
	}
	onnx.ReleasePooledBuffers()
	debug.FreeOSMemory()
}
