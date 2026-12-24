package parser

import "testing"

func TestFirst(t *testing.T) {
	if First("  文書 一覧") != "文書" {
		t.Fatal("先頭の語が異なります")
	}
}
