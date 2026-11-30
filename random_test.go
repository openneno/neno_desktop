package main

import (
	"encoding/json"
	"os/exec"
	"testing"
)

// jsSeeded 用 node 运行网页版 lib/random.js 的 seededRandom, 返回前三个值。
func jsSeeded(t *testing.T, seed string) []float64 {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("没有 node")
	}
	script := `function seededRandom(seedText){let h=1779033703^seedText.length;for(let i=0;i<seedText.length;i++){h=Math.imul(h^seedText.charCodeAt(i),3432918353);h=(h<<13)|(h>>>19)}let a=h>>>0;return function(){a=(a+0x6d2b79f5)|0;let t=Math.imul(a^(a>>>15),1|a);t=(t+Math.imul(t^(t>>>7),61|t))^t;return((t^(t>>>14))>>>0)/4294967296}}
const r=seededRandom(process.argv[1]);console.log(JSON.stringify([r(),r(),r()]))`
	out, err := exec.Command(node, "-e", script, seed).Output()
	if err != nil {
		t.Fatal(err)
	}
	var v []float64
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatal(err)
	}
	return v
}
