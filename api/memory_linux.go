package api

/*
#include <stdlib.h>
#ifdef __GLIBC__
#include <malloc.h>
#endif

static void trim_native_heap(void) {
#ifdef __GLIBC__
    malloc_trim(0);
#endif
}
*/
import "C"

// ONNX allocations live outside Go's heap. glibc can keep hundreds of MiB
// cached in its arenas even after the recognizer is destroyed. Trim on model
// transitions and final Qwen passes, never on microphone callbacks or previews.
func trimNativeHeap() { C.trim_native_heap() }
