package world

import (
	"math/rand/v2"
	"testing"
	"time"
)

func TestTransportLoopSchedule(t *testing.T) {
	start := time.Unix(1000, int64(250*time.Millisecond))
	now := start
	route := busRoute{points: [][3]int{{1, 10, 10}, {1, 11, 10}, {1, 12, 10}}}
	route.buildPath()
	vehicle := func(airplane bool) *entity {
		return &entity{floor: 1, x: 10, y: 10, bus: &bus{
			routes: []busRoute{route}, airplane: airplane, wait: 5 * time.Second,
			at: start, lastLoop: start, nextLoop: start.Add(busWaitPoll),
		}}
	}
	bus, plane := vehicle(false), vehicle(true)
	w := &World{Rules: DefaultRules(), buses: []*entity{bus, plane}, now: func() time.Time { return now }, rnd: rand.New(rand.NewPCG(1, 1))}
	tick := func(at time.Time) {
		now = at
		w.tickBuses()
	}
	if got := bus.bus.secondsToDeparture(start); got != 10 {
		t.Fatalf("departure countdown = %d, want 10 seconds because the first poll falls in the boundary second", got)
	}
	tick(start.Add(5 * time.Second))
	if bus.bus.mode != 0 || plane.bus.mode != 0 {
		t.Fatal("the poll on the wait boundary must still leave vehicles at the station")
	}
	tick(start.Add(6 * time.Second))
	if bus.bus.mode != 0 || plane.bus.mode != 0 {
		t.Fatal("vehicles may only depart at a waiting poll")
	}
	departed := start.Add(10 * time.Second)
	tick(departed)
	if bus.bus.mode != 1 || plane.bus.mode != 1 || w.nextBusLoop() != departed.Add(100*time.Millisecond) {
		t.Fatal("both vehicles should depart on the second poll, with the plane's loop due first")
	}
	tick(departed.Add(100 * time.Millisecond))
	if plane.x != 11 || bus.x != 10 {
		t.Fatal("plane should move after 100ms while bus is still waiting for its 200ms loop")
	}
	tick(departed.Add(200 * time.Millisecond))
	if plane.x != 11 || bus.x != 11 {
		t.Fatal("plane should select its second target and bus should reach its first waypoint")
	}
	tick(departed.Add(300 * time.Millisecond))
	if plane.x != 12 || bus.x != 11 {
		t.Fatal("plane should complete the next leg while bus is still at its first waypoint")
	}
	tick(departed.Add(400 * time.Millisecond))
	if plane.bus.mode != 3 || bus.x != 11 || bus.bus.mode != 1 {
		t.Fatal("plane should start its arrival wait and bus should take one loop to select its next target")
	}
	for !w.nextBusLoop().After(time.Unix(1013, int64(999*time.Millisecond))) {
		tick(w.nextBusLoop())
	}
	if plane.bus.mode != 3 || bus.bus.mode != 3 {
		t.Fatal("strict integer-second arrival check must keep passengers aboard through the boundary second")
	}
	for !w.nextBusLoop().After(time.Unix(1014, int64(500*time.Millisecond))) {
		tick(w.nextBusLoop())
	}
	if plane.bus.mode != 0 || bus.bus.mode != 3 {
		t.Fatal("plane should unload while the later-arriving bus is still waiting")
	}
	for !w.nextBusLoop().After(time.Unix(1015, int64(500*time.Millisecond))) {
		tick(w.nextBusLoop())
	}
	if bus.bus.mode != 0 {
		t.Fatal("bus should unload and begin the next station wait")
	}
	now = now.Add(time.Second)
	w.busStart(bus)
	tick(now)
	if bus.bus.mode != 1 || bus.x != 11 || plane.bus.mode != 0 {
		t.Fatal("a manual departure must wake the vehicle without waiting for its former station poll")
	}
}
