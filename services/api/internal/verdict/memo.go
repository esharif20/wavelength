package verdict

import (
	"sync"

	"github.com/esharif20/wavelength/libs/go/jobclass"
)

// The jobclass title regexes are pure in the title (and seniority), and a
// judge of the archive re-ran them for every job on every call: ~0.9 s of
// a 1.2 s judge of 22k jobs, paid again after every weights save
// (.tsf/review/lag.md R1). Titles repeat across calls, so their classes
// are memoized. Bounded: past maxTitleMemo entries the memo starts again.
var maxTitleMemo = 200_000 // a var so tests can bound it small

var titleMemo struct {
	sync.RWMutex
	m map[string]string
}

func memo(key string, f func() string) string {
	titleMemo.RLock()
	v, ok := titleMemo.m[key]
	titleMemo.RUnlock()
	if ok {
		return v
	}
	v = f()
	titleMemo.Lock()
	if titleMemo.m == nil || len(titleMemo.m) >= maxTitleMemo {
		titleMemo.m = make(map[string]string, 1024)
	}
	titleMemo.m[key] = v
	titleMemo.Unlock()
	return v
}

func titleMemoLen() int {
	titleMemo.RLock()
	defer titleMemo.RUnlock()
	return len(titleMemo.m)
}

func titleSeniority(title string) string {
	return memo("s\x00"+title, func() string { return jobclass.TitleSeniority(title) })
}

func titleField(title string) string {
	return memo("f\x00"+title, func() string { return jobclass.Field(title, "") })
}

func roleType(title, seniority string) string {
	return memo("r\x00"+seniority+"\x00"+title, func() string { return jobclass.RoleType(title, seniority) })
}
