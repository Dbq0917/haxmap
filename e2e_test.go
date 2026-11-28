package haxmap

import (
	"fmt"
	"math"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type Animal struct {
	name string
}

func TestMapCreation(t *testing.T) {
	m := New[int, int]()
	if m.Len() != 0 {
		t.Errorf("new map should be empty but has %d items.", m.Len())
	}

	t.Run("default size is used when zero is provided", func(t *testing.T) {
		m := New[int, int](0)
		index := m.metadata.Load().index
		if len(index) != defaultSize {
			t.Error("map index size is not as expected")
		}
	})
}

func TestOverwrite(t *testing.T) {
	type customUint uint
	m := New[customUint, string]()
	key := customUint(1)
	cat := "cat"
	tiger := "tiger"

	m.Set(key, cat)
	m.Set(key, tiger)

	if m.Len() != 1 {
		t.Errorf("map should contain exactly one element but has %v items.", m.Len())
	}

	item, ok := m.Get(key) // Retrieve inserted element.
	if !ok {
		t.Error("ok should be true for item stored within the map.")
	}
	if item != tiger {
		t.Error("wrong item returned.")
	}
}

func TestSet(t *testing.T) {
	m := New[int, string](4)

	m.Set(4, "cat")
	m.Set(3, "cat")
	m.Set(2, "tiger")
	m.Set(1, "tiger")

	if m.Len() != 4 {
		t.Error("map should contain exactly 4 elements.")
	}
}

// From bug https://github.com/alphadose/haxmap/issues/33
func TestSet2(t *testing.T) {
	h := New[int, string]()
	for i := 1; i <= 10; i++ {
		h.Set(i, strconv.Itoa(i))
	}
	for i := 1; i <= 10; i++ {
		h.Del(i)
	}
	for i := 1; i <= 10; i++ {
		h.Set(i, strconv.Itoa(i))
	}
	for i := 1; i <= 10; i++ {
		id, ok := h.Get(i)
		if !ok {
			t.Error("ok should be true for item stored within the map.")
		}
		if id != strconv.Itoa(i) {
			t.Error("item is not as expected.")
		}
	}
}

func TestGet(t *testing.T) {
	m := New[string, string]()
	cat := "cat"
	key := "animal"

	_, ok := m.Get(key) // Get a missing element.
	if ok {
		t.Error("ok should be false when item is missing from map.")
	}

	m.Set(key, cat)

	_, ok = m.Get("human") // Get a missing element.
	if ok {
		t.Error("ok should be false when item is missing from map.")
	}

	value, ok := m.Get(key) // Retrieve inserted element.
	if !ok {
		t.Error("ok should be true for item stored within the map.")
	}

	if value != cat {
		t.Error("item was modified.")
	}
}

func TestGrow(t *testing.T) {
	m := New[uint, uint]()
	m.Grow(63)
	d := m.metadata.Load()
	log := int(math.Log2(64))
	expectedSize := uintptr(strconv.IntSize - log)
	if d.keyshifts != expectedSize {
		t.Errorf("Grow operation did not result in correct internal map data structure, Dump -> %#v", d)
	}
}

func TestGrow2(t *testing.T) {
	size := 64
	m := New[int, any](uintptr(size))
	for i := 0; i < 10000; i++ {
		m.Set(i, nil)
		m.Del(i)
		if n := len(m.metadata.Load().index); n != size {
			t.Fatalf("map should not be resized, new size: %d", n)
		}
	}
}

func TestFillrate(t *testing.T) {
	m := New[int, any]()
	for i := 0; i < 1000; i++ {
		m.Set(i, nil)
	}
	for i := 0; i < 1000; i++ {
		m.Del(i)
	}
	if fr := m.Fillrate(); fr != 0 {
		t.Errorf("Fillrate should be zero when the map is empty, fillrate: %v", fr)
	}
}

func TestDelete(t *testing.T) {
	m := New[int, *Animal]()
	cat := &Animal{"cat"}
	tiger := &Animal{"tiger"}

	m.Set(1, cat)
	m.Set(2, tiger)
	m.Del(0)
	m.Del(3, 4, 5)
	if m.Len() != 2 {
		t.Error("map should contain exactly two elements.")
	}
	m.Del(1, 2, 1)

	if m.Len() != 0 {
		t.Error("map should be empty.")
	}

	_, ok := m.Get(1) // Get a missing element.
	if ok {
		t.Error("ok should be false when item is missing from map.")
	}
}

// From bug https://github.com/alphadose/haxmap/issues/11
func TestDelete2(t *testing.T) {
	m := New[int, string]()
	m.Set(1, "one")
	m.Del(1) // delegate key 1
	if m.Len() != 0 {
		t.Fail()
	}
	// Still can traverse the key/value pair ？
	m.ForEach(func(key int, value string) bool {
		t.Fail()
		return true
	})
}

// from https://pkg.go.dev/sync#Map.LoadOrStore
func TestGetOrSet(t *testing.T) {
	var (
		m    = New[int, string]()
		data = "one"
	)
	if val, loaded := m.GetOrSet(1, data); loaded {
		t.Error("Value should not have been present")
	} else if val != data {
		t.Error("Returned value should be the same as given value if absent")
	}
	if val, loaded := m.GetOrSet(1, data); !loaded {
		t.Error("Value should have been present")
	} else if val != data {
		t.Error("Returned value should be the same as given value")
	}
}

func TestGetOrComputeConcurrent(t *testing.T) {
	const (
		key         = 7
		expected    = 42
		goroutines  = 64
		waitTimeout = time.Second
	)

	m := New[int, int]()
	start := make(chan struct{})
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	results := make(chan int, goroutines)
	loadedResults := make(chan bool, goroutines)
	var calls int32
	var wg sync.WaitGroup

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			value, loaded := m.GetOrCompute(key, func() int {
				if atomic.AddInt32(&calls, 1) == 1 {
					started <- struct{}{}
				}
				<-release
				return expected
			})
			results <- value
			loadedResults <- loaded
		}()
	}

	close(start)
	select {
	case <-started:
	case <-time.After(waitTimeout):
		t.Fatal("value constructor did not start")
	}

	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	close(results)
	close(loadedResults)

	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("value constructor called %d times, want 1", got)
	}
	var loadedCount int
	for loaded := range loadedResults {
		if loaded {
			loadedCount++
		}
	}
	if loadedCount != goroutines-1 {
		t.Errorf("got %d loaded results, want %d", loadedCount, goroutines-1)
	}
	for value := range results {
		if value != expected {
			t.Errorf("got value %d, want %d", value, expected)
		}
	}
}

func TestGetWaitsForInFlightCompute(t *testing.T) {
	const (
		key      = 1
		expected = 99
	)

	m := New[int, int]()
	started := make(chan struct{})
	release := make(chan struct{})
	ownerResult := make(chan int)
	getResult := make(chan int)
	getLoaded := make(chan bool)
	var waiterCalls int32

	go func() {
		value, _ := m.GetOrCompute(key, func() int {
			close(started)
			<-release
			return expected
		})
		ownerResult <- value
	}()

	<-started
	go func() {
		value, loaded := m.GetOrCompute(key, func() int {
			atomic.AddInt32(&waiterCalls, 1)
			return -1
		})
		getResult <- value
		getLoaded <- loaded
	}()
	go func() {
		value, _ := m.Get(key)
		getResult <- value
		getLoaded <- true
	}()

	select {
	case value := <-getResult:
		close(release)
		t.Fatalf("GetOrCompute or Get returned %d before the value was ready", value)
	case <-time.After(100 * time.Millisecond):
	}

	close(release)
	if value := <-ownerResult; value != expected {
		t.Errorf("constructor returned %d, want %d", value, expected)
	}
	for i := 0; i < 2; i++ {
		if value := <-getResult; value != expected {
			t.Errorf("waiter returned %d, want %d", value, expected)
		}
		if loaded := <-getLoaded; !loaded {
			t.Error("waiter should have loaded the computed value")
		}
	}
	if got := atomic.LoadInt32(&waiterCalls); got != 0 {
		t.Errorf("waiter constructor called %d times, want 0", got)
	}
}

func TestGetOrComputeDoesNotBlockOtherKeys(t *testing.T) {
	const (
		key         = 1
		waitTimeout = time.Second
	)

	m := New[int, int](2)
	started := make(chan struct{})
	release := make(chan struct{})
	ownerDone := make(chan struct{})
	var releaseOnce sync.Once
	releaseCompute := func() {
		releaseOnce.Do(func() {
			close(release)
		})
	}
	defer releaseCompute()

	go func() {
		m.GetOrCompute(key, func() int {
			close(started)
			<-release
			return 1
		})
		close(ownerDone)
	}()
	<-started

	growDone := make(chan struct{})
	go func() {
		m.Grow(1024)
		close(growDone)
	}()
	select {
	case <-growDone:
	case <-time.After(waitTimeout):
		t.Fatal("Grow was blocked by an in-flight compute")
	}

	writesDone := make(chan struct{})
	go func() {
		for i := 100; i < 1000; i++ {
			m.Set(i, i)
		}
		close(writesDone)
	}()
	select {
	case <-writesDone:
	case <-time.After(waitTimeout):
		t.Fatal("writes to other keys were blocked by an in-flight compute")
	}

	if value, ok := m.Get(500); !ok || value != 500 {
		t.Errorf("Get(500) = %d, %v; want 500, true", value, ok)
	}

	releaseCompute()
	select {
	case <-ownerDone:
	case <-time.After(waitTimeout):
		t.Fatal("in-flight compute did not finish")
	}
}

func TestGetOrComputeDifferentKeysConcurrent(t *testing.T) {
	const waitTimeout = time.Second

	m := New[int, int]()
	started := make(chan int, 2)
	release := make(chan struct{})
	results := make(chan int, 2)
	var releaseOnce sync.Once
	releaseComputes := func() {
		releaseOnce.Do(func() {
			close(release)
		})
	}
	defer releaseComputes()

	var wg sync.WaitGroup
	for _, key := range []int{1, 2} {
		key := key
		wg.Add(1)
		go func() {
			defer wg.Done()
			value, _ := m.GetOrCompute(key, func() int {
				started <- key
				<-release
				return key
			})
			results <- value
		}()
	}

	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(waitTimeout):
			t.Fatal("constructors for different keys were serialized")
		}
	}

	releaseComputes()
	wg.Wait()
	close(results)
	for value := range results {
		if value != 1 && value != 2 {
			t.Errorf("got unexpected value %d", value)
		}
	}
}

func TestForEach(t *testing.T) {
	m := New[int, *Animal]()

	m.ForEach(func(i int, a *Animal) bool {
		t.Errorf("map should be empty but got key -> %d and value -> %#v.", i, a)
		return true
	})

	itemCount := 16
	for i := itemCount; i > 0; i-- {
		m.Set(i, &Animal{strconv.Itoa(i)})
	}

	counter := 0
	m.ForEach(func(i int, a *Animal) bool {
		if a == nil {
			t.Error("Expecting an object.")
		}
		counter++
		return true
	})

	if counter != itemCount {
		t.Error("Returned item count did not match.")
	}
}

func TestClear(t *testing.T) {
	m := New[int, any]()
	for i := 0; i < 100; i++ {
		m.Set(i, nil)
	}
	m.Clear()
	if m.Len() != 0 {
		t.Error("map size should be zero after clear")
	}
	if m.Fillrate() != 0 {
		t.Error("fillrate should be zero after clear")
	}
	log := int(math.Log2(defaultSize))
	expectedSize := uintptr(strconv.IntSize - log)
	if m.metadata.Load().keyshifts != expectedSize {
		t.Error("keyshift is not as expected after clear")
	}
	for i := 0; i < 100; i++ {
		if _, ok := m.Get(i); ok {
			t.Error("the entries should not be existing in the map after clear")
		}
	}
}

func TestMapParallel(t *testing.T) {
	max := 10
	dur := 2 * time.Second
	m := New[int, int]()
	do := func(t *testing.T, max int, d time.Duration, fn func(*testing.T, int)) <-chan error {
		t.Helper()
		done := make(chan error)
		var times int64
		// This goroutines will terminate test in case if closure hangs.
		go func() {
			for {
				select {
				case <-time.After(d + 500*time.Millisecond):
					if atomic.LoadInt64(&times) == 0 {
						done <- fmt.Errorf("closure was not executed even once, something blocks it")
					}
					close(done)
				case <-done:
				}
			}
		}()
		go func() {
			timer := time.NewTimer(d)
			defer timer.Stop()
		InfLoop:
			for {
				for i := 0; i < max; i++ {
					select {
					case <-timer.C:
						break InfLoop
					default:
					}
					fn(t, i)
					atomic.AddInt64(&times, 1)
				}
			}
			close(done)
		}()
		return done
	}
	wait := func(t *testing.T, done <-chan error) {
		t.Helper()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	// Initial fill.
	for i := 0; i < max; i++ {
		m.Set(i, i)
	}
	t.Run("set_get", func(t *testing.T) {
		doneSet := do(t, max, dur, func(t *testing.T, i int) {
			m.Set(i, i)
		})
		doneGet := do(t, max, dur, func(t *testing.T, i int) {
			if _, ok := m.Get(i); !ok {
				t.Errorf("missing value for key: %d", i)
			}
		})
		wait(t, doneSet)
		wait(t, doneGet)
	})
	t.Run("delete", func(t *testing.T) {
		doneDel := do(t, max, dur, func(t *testing.T, i int) {
			m.Del(i)
		})
		wait(t, doneDel)
	})
}

func TestMapConcurrentWrites(t *testing.T) {
	blocks := New[string, struct{}]()

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {

		wg.Add(1)
		go func(blocks *Map[string, struct{}], i int) {
			defer wg.Done()

			blocks.Set(strconv.Itoa(i), struct{}{})

			wg.Add(1)
			go func(blocks *Map[string, struct{}], i int) {
				defer wg.Done()

				blocks.Get(strconv.Itoa(i))
			}(blocks, i)
		}(blocks, i)
	}

	wg.Wait()
}

// Collision test case when hash key is 0 in value for all entries
func TestHash0Collision(t *testing.T) {
	m := New[string, int]()
	staticHasher := func(key string) uintptr {
		return 0
	}
	m.SetHasher(staticHasher)
	m.Set("1", 1)
	m.Set("2", 2)
	_, ok := m.Get("1")
	if !ok {
		t.Error("1 not found")
	}
	_, ok = m.Get("2")
	if !ok {
		t.Error("2 not found")
	}
}

// test map freezing issue
// https://github.com/alphadose/haxmap/issues/7
// https://github.com/alphadose/haxmap/issues/8
// Update:- Solved now
func TestInfiniteLoop(t *testing.T) {
	t.Run("infinite loop", func(b *testing.T) {
		m := New[int, int](512)
		for i := 0; i < 112050; i++ {
			if i > 112024 {
				m.Set(i, i) // set debug point here and step into until .inject
			} else {
				m.Set(i, i)
			}
		}
	})
}

// https://github.com/alphadose/haxmap/issues/18
// test compare and swap
func TestCAS(t *testing.T) {
	type custom struct {
		val int
	}
	m := New[string, custom]()
	m.Set("1", custom{val: 1})
	if m.CompareAndSwap("1", custom{val: 420}, custom{val: 2}) {
		t.Error("Invalid Compare and Swap")
	}
	if !m.CompareAndSwap("1", custom{val: 1}, custom{val: 2}) {
		t.Error("Compare and Swap Failed")
	}
	val, ok := m.Get("1")
	if !ok {
		t.Error("Key doesnt exists")
	}
	if val.val != 2 {
		t.Error("Invalid Compare and Swap value returned")
	}
}

// https://github.com/alphadose/haxmap/issues/18
// test swap
func TestSwap(t *testing.T) {
	m := New[string, int]()
	m.Set("1", 1)
	val, swapped := m.Swap("1", 2)
	if !swapped {
		t.Error("Swap failed")
	}
	if val != 1 {
		t.Error("Old value not returned in swal")
	}
	val, ok := m.Get("1")
	if !ok {
		t.Error("Key doesnt exists")
	}
	if val != 2 {
		t.Error("New value not set")
	}
}
