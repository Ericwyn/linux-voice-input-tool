package api

import "testing"

func TestLongAudioChunks(t *testing.T) {
	for _, n := range []int{1, 12 * 16000, 12*16000 + 1, 50*16000 + 200} {
		buf := make([]float32, n)
		sum := 0
		for len(buf) > 0 {
			cut := chunkSize(buf)
			if cut < 1 || cut > 12*16000 || cut > len(buf) {
				t.Fatal(cut)
			}
			if n >= 16000 && cut < 16000 {
				t.Fatal("short tail", cut)
			}
			sum += cut
			buf = buf[cut:]
		}
		if sum != n {
			t.Fatal(sum, n)
		}
	}
}
