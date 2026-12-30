package tui

import (
	"testing"
	"time"
)

func TestProbeLP767(t *testing.T) {
	m, sess := newLongPressModel(t, 100, 30)
	old := remoteKeyHoldTime
	setRemoteKeyHoldTime(30 * time.Millisecond)
	defer setRemoteKeyHoldTime(old)
	m.remoteFocus = "ok"
	// Exact long test body (fresh model): the real timer fires by itself,
	// then the key-up is a NEW press/release of ok. After the key-up, the
	// old ok hold must still be released as end/long. But the key-up is a
	// new press that must REPLACE the old hold: the old ok must be sent
	// end/long before the new ok's short.
	m.beginRemoteLongPress("ok")
	time.Sleep(100 * time.Millisecond)
	// Now release with the same key: press+release enter
	runCmd(t, update(t, m, key("enter")))
	time.Sleep(50 * time.Millisecond)
	// print gen before and after
	t.Logf("after key-up: lp=%+v gen=%d actions=%v calls=%v", m.lpState.current, genOf(m), sess.actions(), sess.calls)
}
