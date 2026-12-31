// Package model is the state of the benchmark app: a list of 1000 items, of
// which five on the first page change with every tick. The feed starts when
// the user presses s.
package model

import (
	"os"
	"strconv"
	"sync"
	"time"
)

const (
	Items   = 1000
	page    = 38
	perTick = 5
)

type Model struct {
	mu       sync.Mutex
	Values   [Items]uint32
	Tick     uint32
	Sel, Top int
}

func (m *Model) Lock()   { m.mu.Lock() }
func (m *Model) Unlock() { m.mu.Unlock() }

// Step applies the next tick.
func (m *Model) Step() {
	m.Tick++
	for k := uint32(0); k < perTick; k++ {
		m.Values[(m.Tick*perTick+k*7)%page] = (m.Tick*2654435761 + k*40503) % 1000000
	}
}

// Move moves the selection, and the page of rows with it, and returns how far
// the page moved.
func (m *Model) Move(d, rows int) int {
	m.Sel = min(max(m.Sel+d, 0), Items-1)
	old := m.Top
	m.Top = max(min(m.Top, m.Sel), m.Sel-rows+1)
	return m.Top - old
}

func env(name string) int {
	n, _ := strconv.Atoi(os.Getenv(name))
	return n
}

// Rate is the number of ticks per second.
func Rate() int { return env("RATE") }

// Feed는 인자와 반환값이 없는 함수 tick을 받아 초당 RATE회 속도로 총 TICKS회 호출한다.
func Feed(tick func()) {
	// 환경 변수 RATE에서 초당 호출 횟수를 읽는다.
	rate := Rate()
	// RATE가 0이거나 설정되지 않았으면 tick을 호출하지 않고 종료한다.
	if rate == 0 {
		return
	}

	// 현재 시각을 첫 호출 예정 시각을 계산할 기준으로 삼는다.
	next := time.Now()
	// 환경 변수 TICKS에 지정한 횟수만큼 반복한다.
	for range env("TICKS") {
		// 1초를 rate로 나눈 간격을 이전 예정 시각에 더한다. RATE가 10이면 간격은 100ms다.
		// 이렇게 하면 tick 실행 시간만큼 다음 호출이 매번 뒤로 밀리는 것을 줄일 수 있다.
		next = next.Add(time.Second / time.Duration(rate))
		// 예정 시각까지 남은 시간만큼 기다린다. 이미 지났다면 바로 진행한다.
		time.Sleep(time.Until(next))
		// main에서 넘겨준 함수를 실행해 데이터를 갱신하고 화면을 다시 그리도록 알린다.
		tick()
	}
}
