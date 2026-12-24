package search

import (
	"reflect"
	"regexp"
	"testing"
)

func TestRanges(t *testing.T) {
	for _, tc := range []struct {
		body string
		b, a int
		want []LineRange
	}{
		{"", 1, 2, nil},
		{"a\nb", 1, 2, nil},
		{"x\na\nb\nx", 1, 1, []LineRange{{0, 4}}},
		{"x\na\nx\nb\nc\nd\nx", 1, 1, []LineRange{{0, 4}, {5, 7}}},
		{"x\na\nx", 0, 0, []LineRange{{0, 1}, {2, 3}}},
		{"a\nb\nx\nc\nd", 2, 0, []LineRange{{0, 3}}},
		{"a\nb\nx\nc\nd", 0, 2, []LineRange{{2, 5}}},
	} {
		s := Parse([]byte(tc.body))
		hits := Find(s.Lines, regexp.MustCompile("x"))
		got := Ranges(len(s.Lines), hits, tc.b, tc.a)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%+v: %v", tc, got)
		}
	}
}
func TestReuse(t *testing.T) {
	var cache Cache
	s := Parse([]byte("a\nx\nb"))
	re := regexp.MustCompile("x")
	hits := cache.Matches(s, re)
	if &cache.Matches(s, re)[0] != &hits[0] || &cache.MatchesFrom(s, re, 1)[0] != &hits[0] || len(cache.MatchesFrom(s, re, 2)) != 0 {
		t.Fatal("repeated search")
	}
	if len(cache.Matches(Parse([]byte("a\ny\nb")), re)) != 0 || cache.Matches(s, regexp.MustCompile("b"))[0].Line != 2 {
		t.Fatal("stale match")
	}
}
