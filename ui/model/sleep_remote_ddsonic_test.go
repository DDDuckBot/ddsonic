package model

// ddsonic: the sleep timer from the command line and IPC (the V2 "sleep"
// operation, sleep_ddsonic.go). It drives the same timer as Z.

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/ipc"
)

// sleepOp sends the V2 sleep operation and returns its job.
func (r *sleepRig) sleepOp(params string) ipc.Job {
	r.t.Helper()
	msg := v2(r.t, "sleep", params)
	r.send(msg)
	job, ok := msg.Jobs.Get(msg.JobID)
	if !ok {
		r.t.Fatal("no job")
	}
	return job
}

func TestSleepOperationStartArmsTheTimerAndExpiryPauses(t *testing.T) {
	r := newSleepRig(t, 30*time.Second)
	job := r.sleepOp(`{"name":"start","value":20}`)
	if job.State != ipc.JobSucceeded {
		t.Fatalf("job %s %v", job.State, job.Error)
	}
	if got, want := string(job.Result), `{"ok":true,"sleep":{"active":true,"remaining_seconds":1200}}`; got != want {
		t.Errorf("result %s, want %s", got, want)
	}
	if got := r.m.sleepBadge(); got != "[Sleep 20m]" {
		t.Errorf("badge %q", got)
	}
	r.tick(19*time.Minute + 40*time.Second)
	if !slices.Equal(r.e.fades, []string{"until 20m0s"}) {
		t.Errorf("fades %q, want the configured fade ending at the deadline", r.e.fades)
	}
	r.tick(20 * time.Minute)
	if !r.e.paused || r.armed() {
		t.Errorf("paused %v armed %v; want paused at the deadline, timer ended", r.e.paused, r.armed())
	}
	if r.e.volume != -7 || r.e.setVolumeCalls != 0 {
		t.Errorf("volume %v (%d calls); the user's volume must not change", r.e.volume, r.e.setVolumeCalls)
	}
	if r.m.playlist.Index() != 1 || r.m.playlist.Len() != 3 {
		t.Errorf("queue moved: index %d of %d", r.m.playlist.Index(), r.m.playlist.Len())
	}
}

func TestSleepOperationStatus(t *testing.T) {
	r := newSleepRig(t, 30*time.Second)
	if got := string(r.sleepOp(`{"name":"status"}`).Result); got != `{"ok":true,"sleep":{"active":false}}` {
		t.Errorf("off: %s", got)
	}
	r.press(1) // Z: 15 minutes
	// 569.5 s left: rounded up, as the badge is.
	r.now = sleepT0.Add(5*time.Minute + 30*time.Second + 500*time.Millisecond)
	if got := string(r.sleepOp(`{"name":"status"}`).Result); got != `{"ok":true,"sleep":{"active":true,"remaining_seconds":570}}` {
		t.Errorf("armed: %s", got)
	}
	r.tick(14*time.Minute + 50*time.Second)
	if got := string(r.sleepOp(`{"name":"status"}`).Result); got != `{"ok":true,"sleep":{"active":true,"remaining_seconds":10,"fading":true}}` {
		t.Errorf("fading: %s", got)
	}
	if !r.m.sleep.fading || len(r.e.fades) != 1 {
		t.Errorf("status changed the fade: fading %v, fades %q", r.m.sleep.fading, r.e.fades)
	}
}

// Off and a new start during the fade bring the sound straight back, as Z
// does; neither counts as a transport command.
func TestSleepOperationDuringTheFade(t *testing.T) {
	t.Run("off", func(t *testing.T) {
		r := newSleepRig(t, 30*time.Second)
		r.fading()
		job := r.sleepOp(`{"name":"OFF"}`) // names are case-insensitive, as shuffle's are
		if string(job.Result) != `{"ok":true,"sleep":{"active":false}}` {
			t.Errorf("result %s", job.Result)
		}
		if r.armed() || r.m.sleep.fading || !slices.Equal(r.e.fades, []string{"until 15m0s", "cancel"}) {
			t.Errorf("armed %v fading %v fades %q", r.armed(), r.m.sleep.fading, r.e.fades)
		}
		r.tick(16 * time.Minute)
		if r.e.paused {
			t.Error("paused after off")
		}
	})
	t.Run("start", func(t *testing.T) {
		r := newSleepRig(t, 30*time.Second)
		r.fading() // at t0+14m40s
		job := r.sleepOp(`{"name":"start","value":5}`)
		if string(job.Result) != `{"ok":true,"sleep":{"active":true,"remaining_seconds":300}}` {
			t.Errorf("result %s", job.Result)
		}
		if r.m.sleep.fading || !slices.Equal(r.e.fades, []string{"until 15m0s", "cancel"}) {
			t.Errorf("fading %v fades %q", r.m.sleep.fading, r.e.fades)
		}
		r.tick(15*time.Minute + time.Second)
		if r.e.paused {
			t.Error("paused at the old deadline")
		}
		r.tick(19*time.Minute + 40*time.Second)
		if !r.e.paused {
			t.Error("not paused at the new deadline")
		}
	})
}

func TestSleepOperationOffWhenOff(t *testing.T) {
	r := newSleepRig(t, 30*time.Second)
	job := r.sleepOp(`{"name":"off"}`)
	if job.State != ipc.JobSucceeded || string(job.Result) != `{"ok":true,"sleep":{"active":false}}` {
		t.Errorf("job %s %s", job.State, job.Result)
	}
	if len(r.e.fades) != 0 {
		t.Errorf("fades %q", r.e.fades)
	}
}

// Invalid requests fail with invalid_params and leave the timer alone.
func TestSleepOperationRejectsInvalidParams(t *testing.T) {
	for _, params := range []string{``, `{}`, `{"name":"bogus"}`, `{"name":"start"}`, `{"name":"start","value":0}`,
		`{"name":"start","value":-5}`, `{"name":"start","value":1.5}`, `{"name":"start","value":1441}`,
		`{"value":10}`, `{"name":"off","value":10}`, `{"name":"status","value":10}`} {
		r := newSleepRig(t, 30*time.Second)
		r.press(1) // 15 minutes
		job := r.sleepOp(params)
		if job.State != ipc.JobFailed || job.Error == nil || job.Error.Code != ipc.V2ErrorCodeInvalidParams {
			t.Errorf("%s: job %s %v, want invalid_params", params, job.State, job.Error)
		}
		if r.m.sleep.deadline != sleepT0.Add(15*time.Minute) {
			t.Errorf("%s: deadline changed", params)
		}
	}
}

// Z after a remote start steps to the next preset longer than the time set.
func TestSleepOperationThenZ(t *testing.T) {
	for _, tt := range []struct {
		minutes int
		next    time.Duration // zero: Off
	}{{5, 15 * time.Minute}, {20, 30 * time.Minute}, {30, 45 * time.Minute}, {120, 0}} {
		r := newSleepRig(t, 30*time.Second)
		r.sleepOp(`{"name":"start","value":` + strconv.Itoa(tt.minutes) + `}`)
		r.press(1)
		want := time.Time{}
		if tt.next != 0 {
			want = sleepT0.Add(tt.next)
		}
		if r.m.sleep.deadline != want {
			t.Errorf("%d min, then Z: deadline %v, want %v", tt.minutes, r.m.sleep.deadline.Sub(sleepT0), tt.next)
		}
	}
}

// StartSleepTimer is the --sleep startup duration: the same timer.
func TestStartSleepTimer(t *testing.T) {
	r := newSleepRig(t, 30*time.Second)
	r.m.StartSleepTimer(45 * time.Minute)
	if r.m.sleep.deadline != sleepT0.Add(45*time.Minute) || r.m.sleepBadge() != "[Sleep 45m]" {
		t.Errorf("deadline %v badge %q", r.m.sleep.deadline.Sub(sleepT0), r.m.sleepBadge())
	}
	r.tick(45 * time.Minute)
	if !r.e.paused {
		t.Error("not paused at the deadline")
	}
}
