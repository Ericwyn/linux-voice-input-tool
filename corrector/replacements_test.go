package corrector

import (
	"fmt"
	"strings"
	"testing"
)

func TestForceReplacements(t *testing.T) {
	set, err := ParseReplacements(" 金牌,奖牌 \r\n金牌模型， 精排模型\n\n精排模型,下一阶段\n瑞迪斯,Redis\n瑞迪斯,Redis\nRedis,REDIS")
	if err != nil {
		t.Fatal(err)
	}
	if got := set.Apply("金牌模型和金牌，瑞迪斯与瑞迪斯 / Redis redis"); got != "精排模型和奖牌，Redis与Redis / REDIS redis" {
		t.Fatal(got)
	}
	if got := set.String(); got != "金牌,奖牌\n金牌模型,精排模型\n精排模型,下一阶段\n瑞迪斯,Redis\nRedis,REDIS" {
		t.Fatal(got)
	}
	for _, line := range []string{"x", "x,", ",y", "x,a,b", "金牌,黄金"} {
		if _, err = ParseReplacements("金牌,奖牌\n\n" + line); err == nil || !strings.Contains(err.Error(), "第 3 行") {
			t.Errorf("incorrect row for %q: %v", line, err)
		}
	}
}

func TestLargeReplacementList(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&b, "术语%d,Term%d\n", i, i)
	}
	set, err := ParseReplacements(b.String())
	if err != nil {
		t.Fatal(err)
	}
	if got := set.Apply("术语1999 和 术语100"); got != "Term1999 和 Term100" {
		t.Fatal(got)
	}
}
