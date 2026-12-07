// Package meterfake is a test double of the measuring firmware of analyze/firmware: a Noise native API
// server (internal/apiclient/apitest) that offers the meter entities, speaks the meter grammar of
// internal/analyze/meterline and runs the plan it is given on a model.Plant. It is imported only by tests.
//
// The device runs lockstep on virtual time: time stands still while it is idle and advances only while a
// segment runs, as fast as the host takes the data. A real board runs in real time, so the double has one
// artefact of its own: at the end of a dwell with an empty queue it flushes its partial batch and waits up to
// Options.QueueWait of host time (the injected clock) for another Q command before it ends the queue
// (the end event, 0 %). Message order is then what a real board gives a timely host: the go event of a
// segment before the sample record that carries the stamp of the switch, records tagged with the segment
// in force, batches flushed before an event.
package meterfake

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
	"github.com/zeroflow/esphome-sil/internal/apiclient/apiproto"
	"github.com/zeroflow/esphome-sil/internal/apiclient/apitest"
	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// Options describes the fake device; the zero value is a healthy Rev 4.0 board on port 1.
type Options struct {
	// Port is the fan port whose plant is simulated (1..4); default 1. The other ports count nothing.
	Port int
	// MaxDuty is the PWM full scale (k of max); default 2047, the 11 bits of the C6 ledc at 25 kHz.
	MaxDuty uint32
	// SampleMS and Batch are the sample period and records per publish at boot; default 100 and 5.
	SampleMS, Batch int
	// ESPHome, Name and MAC are what the device reports about itself. The tests assert that none of them
	// reaches a recording, a result or a message.
	ESPHome, Name, MAC string
	// Proto is the proto of the info text; default 1.
	Proto int
	// StockPorts are the ports that have a stock 'Stock Fan N Speed' sensor: nil means 1..4, an empty
	// non-nil slice means none.
	StockPorts []int
	// QueueWait is how long, in host time on Clock, the device waits at an empty-queue dwell end for another
	// Q command; default 1 s (a test double artefact, not firmware behaviour).
	QueueWait time.Duration
	// Clock times QueueWait; default clock.NewReal().
	Clock clock.Clock

	// The faults. Each is off in the zero value.

	// DropPublishes are the 1-based numbers of the S line publishes the device loses: the line is never sent,
	// its records are a hole in the seq (D-15). The publishes of the host's preflight hold (records of segment
	// meterline.PreflightSeg) are neither counted nor dropped, so a test can name the publishes of its plan.
	DropPublishes []int
	// EndEarlyAt, when above 0, makes the device end its queue at the end of that plan segment index (the end
	// event, 0 %) whatever has been queued, without waiting for another Q.
	EndEarlyAt int
	// RebootAt, when above 0, reboots the device once at that device time: time and seq restart, the queue is
	// gone, everything is 0 % and an fs boot event is published.
	RebootAt time.Duration
	// Silent makes the device stop publishing anything at device time SilentAfter (the connection stays up);
	// Silenced closes at that moment.
	Silent      bool
	SilentAfter time.Duration
	// OmitEntity is the name of an entity the device does not offer.
	OmitEntity string
	// OtherPortPulsesPerS are the pulse rates of the ports other than Port, counted from device time
	// OtherPortFrom (zero: from device time zero).
	OtherPortPulsesPerS [4]float64
	OtherPortFrom       time.Duration
	// NoAbortAck makes the device obey an X command (everything to 100 %, the queue cleared) without publishing
	// the fs abort event: the unacknowledged abort.
	NoAbortAck bool
	// SkewRecordK makes every sample record of a running segment report k+1 instead of the applied level.
	SkewRecordK bool
}

func (o Options) withDefaults() Options {
	if o.Port == 0 {
		o.Port = 1
	}
	if o.MaxDuty == 0 {
		o.MaxDuty = 2047
	}
	if o.SampleMS == 0 {
		o.SampleMS = 100
	}
	if o.Batch == 0 {
		o.Batch = 5
	}
	if o.ESPHome == "" {
		o.ESPHome = "2026.10.1"
	}
	if o.Name == "" {
		o.Name = "fake-meter-7f3a9c"
	}
	if o.MAC == "" {
		o.MAC = "AA:BB:CC:12:34:56"
	}
	if o.Proto == 0 {
		o.Proto = meterline.Proto
	}
	if o.QueueWait == 0 {
		o.QueueWait = time.Second
	}
	if o.Clock == nil {
		o.Clock = clock.NewReal()
	}
	return o
}

// Entity keys of the fake device.
const (
	keyCommand = 1
	keySamples = 2
	keyEvents  = 3
	keyInfo    = 4
)

func keyStock(port int) uint32 { return uint32(10 + port) }

// qseg is one queued segment.
type qseg struct {
	seg, port int
	k         uint32
	dwell     time.Duration
}

// CommandEntry is one line of the command log: a command line the device received while its client was
// connected, or (Connected false, Text empty) the moment the client went away. Duties are the duties on the four
// ports when the entry was made, before the device acted on the command or ran its disconnect fail-safe.
type CommandEntry struct {
	Text      string
	Connected bool
	Duties    [4]float64
}

// Device is a running fake measuring device.
type Device struct {
	o      Options
	srv    *apitest.Server
	clk    clock.Clock
	plant  *model.Plant
	quit   chan struct{}
	wg     sync.WaitGroup
	serveM sync.Mutex // one client at a time

	mu       sync.Mutex // guards duties, commands, log and sessions
	duties   [4]float64
	commands []string
	log      []CommandEntry
	sessions []*apitest.ServerConn

	silenced   chan struct{} // closed when the device goes silent
	silentOnce sync.Once

	// The retained state of the two text sensors: the last S line and the last event the device published,
	// replayed to a client that subscribes, as the native API does for the current state of every entity. A
	// stale one from an earlier session must never be taken for live data (guarded by mu).
	retainedS, retainedE string

	// Device state, touched only by the goroutine of the client being served.
	now        time.Duration // virtual device time
	seq        uint32
	levels     [4]uint32
	idleK      uint32 // level of every port while no segment runs: 0, or max after an X
	running    bool
	curSeg     int
	curK       uint32
	nextSwitch time.Duration
	queue      []qseg
	sampleMS   int
	batch      int
	batchBuf   []meterline.Record
	publishes  int
	fsReason   string
	fsT        int64
	dead       bool // a write to the client failed
	silent     bool // the device has gone silent: it publishes nothing more
	rebooted   bool
}

// New starts a fake device that simulates the fan p on Options.Port with the noise seed seed and accepts one
// Noise client at a time with the 32-byte key. Everything is closed when the test ends.
func New(t testing.TB, p model.Params, seed uint64, key []byte, o Options) *Device {
	t.Helper()
	o = o.withDefaults()
	d := &Device{
		o: o, clk: o.Clock, plant: model.NewPlant(p, o.Port, seed), quit: make(chan struct{}), silenced: make(chan struct{}),
		seq: 1, curSeg: -1, sampleMS: o.SampleMS, batch: o.Batch, fsReason: "boot",
	}
	d.srv = apitest.NewServer(t, key, apitest.ServerOptions{
		Name: o.Name, MAC: o.MAC, Entities: d.entities(),
		DeviceInfo: apiproto.DeviceInfo{Name: o.Name, MAC: o.MAC, ESPHomeVersion: o.ESPHome, Model: "esp32c6", FriendlyName: o.Name},
	})
	d.wg.Add(1)
	go d.accept()
	t.Cleanup(d.close)
	return d
}

func (d *Device) entities() []apiproto.Entity {
	ents := []apiproto.Entity{
		{Kind: apiproto.KindText, Key: keyCommand, ObjectID: "meter_command", Name: meterline.EntityCommand},
		{Kind: apiproto.KindTextSensor, Key: keySamples, ObjectID: "meter_samples", Name: meterline.EntitySamples},
		{Kind: apiproto.KindTextSensor, Key: keyEvents, ObjectID: "meter_events", Name: meterline.EntityEvents},
		{Kind: apiproto.KindTextSensor, Key: keyInfo, ObjectID: "meter_info", Name: meterline.EntityInfo},
	}
	for _, p := range d.stockPorts() {
		ents = append(ents, apiproto.Entity{Kind: apiproto.KindSensor, Key: keyStock(p), ObjectID: fmt.Sprintf("stock_fan_%d_speed", p), Name: meterline.EntityStock(p)})
	}
	if d.o.OmitEntity != "" {
		ents = slices.DeleteFunc(ents, func(e apiproto.Entity) bool { return e.Name == d.o.OmitEntity })
	}
	return ents
}

func (d *Device) stockPorts() []int {
	if d.o.StockPorts != nil {
		return d.o.StockPorts
	}
	return []int{1, 2, 3, 4}
}

// Addr is the host:port the device listens on.
func (d *Device) Addr() string { return d.srv.Addr() }

// Silenced is closed once the device has gone silent (Options.Silent).
func (d *Device) Silenced() <-chan struct{} { return d.silenced }

// Duties are the duties on the four ports now: 0 at boot, after the end of the queue and once the client is
// gone (the firmware's own fail-safes); 1.0 after an X command (the host's stop holds 100 %).
func (d *Device) Duties() [4]float64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.duties
}

// CommandLog is the command lines the device has received, in order, each with the duties it found, and an
// entry with Connected false for every moment a client went away. A test reads it to see that an X arrived
// while the client was still connected and that the fans were at 100 % before the disconnect.
func (d *Device) CommandLog() []CommandEntry {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]CommandEntry(nil), d.log...)
}

// Commands are the command lines the device has received, in order.
func (d *Device) Commands() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.commands...)
}

func (d *Device) close() {
	close(d.quit)
	d.mu.Lock()
	sessions := append([]*apitest.ServerConn(nil), d.sessions...)
	d.mu.Unlock()
	for _, sc := range sessions {
		sc.Close()
	}
	d.wg.Wait()
}

func (d *Device) accept() {
	defer d.wg.Done()
	for {
		select {
		case sc := <-d.srv.Conns():
			d.mu.Lock()
			d.sessions = append(d.sessions, sc)
			d.mu.Unlock()
			d.wg.Add(1)
			go func() {
				defer d.wg.Done()
				d.serve(sc)
			}()
		case <-d.quit:
			return
		}
	}
}

// serve is the life of one client connection: it answers commands and, while a plan runs, advances virtual
// time. When the client goes the device runs its fail-safe.
func (d *Device) serve(sc *apitest.ServerConn) {
	d.serveM.Lock()
	defer d.serveM.Unlock()
	d.dead = false
	defer func() {
		d.mu.Lock()
		d.log = append(d.log, CommandEntry{Duties: d.duties})
		d.mu.Unlock()
		d.failsafe(nil, "disconnect")
	}()
	for {
		select {
		case msg, ok := <-sc.Received():
			if !ok || d.handle(sc, msg) {
				return
			}
		case <-d.quit:
			return
		}
		if d.running && d.runPlan(sc) {
			return
		}
	}
}

// handle processes one message of the client; it reports whether the session is over.
func (d *Device) handle(sc *apitest.ServerConn, msg apitest.Message) bool {
	switch msg.Type {
	case apiproto.DisconnectRequest:
		return true
	case apiproto.SubscribeStatesRequest:
		d.sendInitialStates(sc)
	case apiproto.TextCommandRequest:
		key, text, err := apiproto.DecodeTextCommand(msg.Payload)
		if err == nil && key == keyCommand {
			d.command(sc, text)
		}
	}
	return d.dead
}

// sendInitialStates is what a subscribing client gets: the current state of every entity, and
// missing_state or an empty text for those that have not published yet.
func (d *Device) sendInitialStates(sc *apitest.ServerConn) {
	d.send(sc, apiproto.TextStateResponse, apiproto.EncodeTextSensorState(keyCommand, "", false))
	d.mu.Lock()
	rs, re := d.retainedS, d.retainedE
	d.mu.Unlock()
	d.send(sc, apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(keySamples, rs, rs == ""))
	d.send(sc, apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(keyEvents, re, false))
	d.publishInfo(sc)
	for _, p := range d.stockPorts() {
		d.send(sc, apiproto.SensorStateResponse, apiproto.EncodeSensorState(keyStock(p), 0, true))
	}
}

func (d *Device) send(sc *apitest.ServerConn, typ uint16, payload []byte) {
	if d.dead || d.silent {
		return
	}
	if err := sc.Send(typ, payload); err != nil {
		d.dead = true
	}
}

func (d *Device) infoText() string {
	return meterline.FormatInfo(meterline.Info{Proto: d.o.Proto, FW: "fake-0.1", SampleMS: d.sampleMS, Batch: d.batch,
		Ports: meterline.Ports, MaxDuty: d.o.MaxDuty, FSReason: d.fsReason, FST: d.fsT})
}

func (d *Device) publishInfo(sc *apitest.ServerConn) {
	d.send(sc, apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(keyInfo, d.infoText(), false))
}

// event publishes one event line after the partial batch, as the firmware does.
func (d *Device) event(sc *apitest.ServerConn, ev meterline.Event) {
	d.flush(sc)
	text := meterline.FormatEvent(ev)
	d.mu.Lock()
	d.retainedE = text
	d.mu.Unlock()
	d.send(sc, apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(keyEvents, text, false))
}

func (d *Device) errEvent(sc *apitest.ServerConn, code string) {
	d.event(sc, meterline.Event{Kind: "err", Code: code, T: d.now.Microseconds()})
}

// command executes one command line.
func (d *Device) command(sc *apitest.ServerConn, text string) {
	d.mu.Lock()
	d.commands = append(d.commands, text)
	d.log = append(d.log, CommandEntry{Text: text, Connected: true, Duties: d.duties})
	d.mu.Unlock()
	f := strings.Split(text, ",")
	switch f[0] {
	case "X":
		if d.o.NoAbortAck {
			d.failsafe(nil, "abort")
		} else {
			d.failsafe(sc, "abort")
		}
	case "I":
		d.publishInfo(sc)
	case "C":
		ms, e1 := atoi(f, 1)
		batch, e2 := atoi(f, 2)
		switch {
		case len(f) != 3 || e1 != nil || e2 != nil:
			d.errEvent(sc, "bad_command")
		case d.running:
			d.errEvent(sc, "busy")
		default:
			if _, err := meterline.FormatC(ms, batch); err != nil {
				d.errEvent(sc, "out_of_range")
				return
			}
			d.sampleMS, d.batch = ms, batch
			d.event(sc, meterline.Event{Kind: "cfg", SampleMS: ms, Batch: batch, T: d.now.Microseconds()})
			d.publishInfo(sc)
		}
	case "Q":
		d.queueCommand(sc, f)
	default:
		d.errEvent(sc, "bad_command")
	}
}

func atoi(f []string, i int) (int, error) {
	if i >= len(f) {
		return 0, fmt.Errorf("missing field %d", i)
	}
	return strconv.Atoi(f[i])
}

// queueCommand is Q,<seg>,<port>,<duty>,<dwell_ms>: append to the FIFO of four, or start at once when idle.
func (d *Device) queueCommand(sc *apitest.ServerConn, f []string) {
	seg, e1 := atoi(f, 1)
	port, e2 := atoi(f, 2)
	dwellMS, e4 := atoi(f, 4)
	var duty float64
	var e3 error
	if len(f) == 5 {
		duty, e3 = strconv.ParseFloat(f[3], 64)
	}
	switch {
	case len(f) != 5 || e1 != nil || e2 != nil || e3 != nil || e4 != nil:
		d.errEvent(sc, "bad_command")
		return
	case port < 1 || port > meterline.Ports:
		d.errEvent(sc, "bad_port")
		return
	case seg < 0 || seg > meterline.MaxSeg || !(duty >= 0 && duty <= 1) || dwellMS < 10 || dwellMS > 600000 || dwellMS%10 != 0:
		d.errEvent(sc, "out_of_range")
		return
	case len(d.queue) >= 4:
		d.errEvent(sc, "queue_full")
		return
	}
	q := qseg{seg: seg, port: port, k: meterline.Quantise(duty, d.o.MaxDuty), dwell: time.Duration(dwellMS) * time.Millisecond}
	if d.running {
		d.queue = append(d.queue, q)
		return
	}
	d.start(sc, q)
}

// start makes q the segment in force at the current device time and publishes its go event.
func (d *Device) start(sc *apitest.ServerConn, q qseg) {
	d.mu.Lock()
	for p := 1; p <= meterline.Ports; p++ {
		d.levels[p-1] = d.o.MaxDuty
		if p == q.port {
			d.levels[p-1] = q.k
		}
		d.duties[p-1] = meterline.Applied(d.levels[p-1], d.o.MaxDuty)
	}
	d.mu.Unlock()
	d.running, d.curSeg, d.curK = true, q.seg, q.k
	d.nextSwitch = d.now + q.dwell
	d.event(sc, meterline.Event{Kind: "go", Seg: q.seg, T: d.now.Microseconds(), Port: q.port, K: q.k, Max: d.o.MaxDuty})
}

// failsafe clears the queue, stops the plan and sets every port to the level the firmware's rule gives the
// reason: 100 % for the host's X (abort), 0 % for boot and disconnect. sc is nil once the client is gone, and
// then nothing is published.
func (d *Device) failsafe(sc *apitest.ServerConn, reason string) {
	if reason == "abort" {
		d.idle(d.o.MaxDuty)
	} else {
		d.idle(0)
	}
	d.queue, d.running, d.curSeg = nil, false, -1
	d.fsReason, d.fsT = reason, d.now.Microseconds()
	if sc != nil {
		d.event(sc, meterline.Event{Kind: "fs", Reason: reason, T: d.fsT})
		d.publishInfo(sc)
	}
}

// idle sets every port to level k, the level of the idle records (seg -1) until the next segment starts.
func (d *Device) idle(k uint32) {
	d.mu.Lock()
	for i := range d.levels {
		d.levels[i] = k
		d.duties[i] = meterline.Applied(k, d.o.MaxDuty)
	}
	d.mu.Unlock()
	d.idleK = k
}

// plantDuty is the duty the simulated port is driven with.
func (d *Device) plantDuty() float64 {
	return meterline.Applied(d.levels[d.o.Port-1], d.o.MaxDuty)
}

func (d *Device) period() time.Duration { return time.Duration(d.sampleMS) * time.Millisecond }

// record is the sample record of the current device time.
func (d *Device) record() meterline.Record {
	r := meterline.Record{Seq: d.seq, T: d.now.Microseconds(), Seg: -1, K: d.idleK}
	if d.running {
		r.Seg, r.K = d.curSeg, d.curK
		if d.o.SkewRecordK {
			r.K++
		}
	}
	for i, rate := range d.o.OtherPortPulsesPerS {
		if i != d.o.Port-1 {
			r.N[i] = int64(rate * max(0, (d.now-d.o.OtherPortFrom).Seconds()))
		}
	}
	r.N[d.o.Port-1] = d.plant.Pulses()
	d.seq++
	return r
}

// push adds a record to the batch and publishes the batch when it is full.
func (d *Device) push(sc *apitest.ServerConn, r meterline.Record) {
	d.batchBuf = append(d.batchBuf, r)
	if len(d.batchBuf) >= d.batch {
		d.flush(sc)
	}
}

// flush publishes the batch as S lines, none longer than the grammar allows.
func (d *Device) flush(sc *apitest.ServerConn) {
	for len(d.batchBuf) > 0 {
		n := len(d.batchBuf)
		for n > 1 && len(meterline.FormatSamples(d.batchBuf[:n])) > meterline.MaxSamplesLine {
			n--
		}
		line := meterline.FormatSamples(d.batchBuf[:n])
		hold := d.batchBuf[0].Seg == meterline.PreflightSeg
		d.batchBuf = d.batchBuf[n:]
		if !hold {
			d.publishes++
			if slices.Contains(d.o.DropPublishes, d.publishes) {
				continue
			}
		}
		d.mu.Lock()
		d.retainedS = line
		d.mu.Unlock()
		d.send(sc, apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(keySamples, line, false))
	}
	d.batchBuf = nil
}

// stock publishes the stock sensors' 1 s readings.
func (d *Device) stock(sc *apitest.ServerConn) {
	for _, p := range d.stockPorts() {
		rpm := float32(0)
		if p == d.o.Port {
			r, ok := d.plant.Reading()
			if !ok {
				continue
			}
			rpm = float32(r)
		}
		d.send(sc, apiproto.SensorStateResponse, apiproto.EncodeSensorState(keyStock(p), rpm, false))
	}
}

// poll handles the messages that are already there; it reports whether the session is over.
func (d *Device) poll(sc *apitest.ServerConn) bool {
	for !d.dead {
		select {
		case msg, ok := <-sc.Received():
			if !ok || d.handle(sc, msg) {
				return true
			}
		default:
			return false
		}
	}
	return true
}

// runPlan advances virtual time until the queue runs dry; it reports whether the session is over.
func (d *Device) runPlan(sc *apitest.ServerConn) bool {
	for d.running {
		if d.dead {
			return true
		}
		d.plant.Step(d.plantDuty(), model.Tick)
		d.now += model.Tick
		if d.o.Silent && d.now >= d.o.SilentAfter {
			return d.hold(sc)
		}
		if d.o.RebootAt > 0 && !d.rebooted && d.now >= d.o.RebootAt {
			d.reboot(sc)
			return d.dead
		}
		var rec *meterline.Record
		if d.now%d.period() == 0 {
			r := d.record()
			rec = &r
		}
		if d.now >= d.nextSwitch {
			if d.dwellEnd(sc, rec) {
				return true
			}
		} else if rec != nil {
			d.push(sc, *rec)
			if len(d.batchBuf) == 0 && d.poll(sc) {
				return true
			}
		}
		if d.now%time.Second == 0 {
			d.stock(sc)
		}
	}
	return d.dead
}

// dwellEnd handles the end of a dwell at the current time: switch to the next queued segment, or wait for
// one and end the queue. rec is the sample record of this very instant, tagged with the segment that ends.
func (d *Device) dwellEnd(sc *apitest.ServerConn, rec *meterline.Record) bool {
	if d.poll(sc) {
		return true
	}
	if !d.running { // an X command arrived
		return false
	}
	early := d.o.EndEarlyAt > 0 && d.curSeg == d.o.EndEarlyAt
	if early {
		d.queue = nil
	}
	if len(d.queue) > 0 {
		// The event goes first on a tie of stamps, the record of the instant follows it in the new batch.
		q := d.queue[0]
		d.queue = d.queue[1:]
		d.start(sc, q)
		if rec != nil {
			d.push(sc, *rec)
		}
		return false
	}
	if rec != nil {
		d.push(sc, *rec)
	}
	d.flush(sc)
	if !early && d.waitForQueue(sc) {
		return true
	}
	if len(d.queue) > 0 {
		q := d.queue[0]
		d.queue = d.queue[1:]
		d.start(sc, q)
		return false
	}
	if !d.running {
		return false
	}
	ended := d.curSeg
	d.idle(0)
	d.running = false
	d.event(sc, meterline.Event{Kind: "end", Seg: ended, T: d.now.Microseconds()})
	d.curSeg = -1
	// The sampler keeps running while idle: one more record, tagged idle, proves the end of the last segment.
	for {
		d.plant.Step(d.plantDuty(), model.Tick)
		d.now += model.Tick
		if d.now%d.period() == 0 {
			d.push(sc, d.record())
			break
		}
	}
	d.flush(sc)
	return d.dead
}

// waitForQueue waits up to QueueWait of host time for a command that queues a segment; it reports whether
// the session is over.
func (d *Device) waitForQueue(sc *apitest.ServerConn) bool {
	t := d.clk.NewTimer(d.o.QueueWait)
	defer t.Stop()
	for len(d.queue) == 0 && d.running {
		select {
		case msg, ok := <-sc.Received():
			if !ok || d.handle(sc, msg) {
				return true
			}
		case <-t.C():
			return false
		case <-d.quit:
			return true
		}
	}
	return false
}

// hold is the silent device: it publishes nothing more and ignores the client until it goes.
func (d *Device) hold(sc *apitest.ServerConn) bool {
	d.silent = true
	d.silentOnce.Do(func() { close(d.silenced) })
	for {
		select {
		case msg, ok := <-sc.Received():
			if !ok || msg.Type == apiproto.DisconnectRequest {
				return true
			}
		case <-d.quit:
			return true
		}
	}
}

// reboot restarts the device: a new boot with time and seq at the start, nothing queued, every port at
// 0 %, the plant at rest, and the fs boot event.
func (d *Device) reboot(sc *apitest.ServerConn) {
	d.rebooted = true
	d.idle(0)
	d.queue, d.running, d.curSeg, d.batchBuf = nil, false, -1, nil
	d.now, d.seq = 0, 1
	d.plant = model.NewPlant(d.plant.Params(), d.o.Port, 1)
	d.fsReason, d.fsT = "boot", 0
	d.event(sc, meterline.Event{Kind: "fs", Reason: "boot", T: 0})
	d.publishInfo(sc)
}
