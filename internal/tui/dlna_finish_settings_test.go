package tui

import (
	"strings"
	"testing"

	"github.com/leonisauro/castui/internal/config"
)

type nearEndFinishPolicyRecorder struct {
	*fakeSession
	values []bool
}

func (r *nearEndFinishPolicyRecorder) SetNearEndStopAsFinish(enabled bool) {
	r.values = append(r.values, enabled)
}

func TestDLNANearEndFinishPolicyIsExplicitPersistedAndApplied(t *testing.T) {
	m, _ := newTestModel(t)
	if m.dlnaNearEndStopAsFinish {
		t.Fatal("DLNA ambiguous-finish policy must default off")
	}
	recorder := &nearEndFinishPolicyRecorder{fakeSession: newFakeSession()}
	m.tab().session = recorder
	var composition []bool
	m.setDLNANearEndStopAsFinish = func(enabled bool) { composition = append(composition, enabled) }
	update(t, m, key("C"))
	update(t, m, key("5")) // Avance tab in the user-facing Settings screen.
	if m.fullSettingsTab != fullTabPlayback {
		t.Fatalf("Settings shortcut 5 selected tab %d, want Avance", m.fullSettingsTab)
	}
	update(t, m, key("down"))
	if view := strings.Join(m.fullSettingsRows(100), "\n"); strings.Contains(view, "acepta ambigüedad") != m.dlnaNearEndStopAsFinish {
		t.Fatalf("policy row does not reflect default-off state:\n%s", view)
	}
	update(t, m, key("right"))
	if !m.dlnaNearEndStopAsFinish {
		t.Fatal("explicit settings action did not enable DLNA policy")
	}
	state, err := config.Load()
	if err != nil || !state.DLNANearEndStopAsFinish {
		t.Fatalf("enabled policy not persisted: %+v err=%v", state, err)
	}
	for _, width := range []int{40, 100} {
		m.width = width
		m.fullSettingsIdx = 0
		queueView := renderString(m)
		if !strings.Contains(queueView, "Avance") || !strings.Contains(queueView, "autoavance") {
			t.Fatalf("queue setting is not discoverable at width %d:\n%s", width, queueView)
		}
		m.fullSettingsIdx = 1
		dlnaView := renderString(m)
		if !strings.Contains(dlnaView, "Avance") || !strings.Contains(dlnaView, "DLNA") {
			t.Fatalf("DLNA policy is not discoverable at width %d:\n%s", width, dlnaView)
		}
	}
	if len(composition) != 1 || !composition[0] || len(recorder.values) != 1 || !recorder.values[0] {
		t.Fatalf("policy did not reach current and future sessions: composition=%v current=%v", composition, recorder.values)
	}
	m.fullSettingsResetRow()
	state, err = config.Load()
	if err != nil || state.DLNANearEndStopAsFinish || m.dlnaNearEndStopAsFinish {
		t.Fatalf("reset did not restore fail-closed default: %+v err=%v", state, err)
	}
	if len(composition) != 2 || composition[1] || len(recorder.values) != 2 || recorder.values[1] {
		t.Fatalf("reset did not disable current and future sessions: composition=%v current=%v", composition, recorder.values)
	}
}
