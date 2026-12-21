package box

import "github.com/cosscom/shipyard/internal/integrations/adapters"

// A Claude chat the ledger has lost listed as working for good: the ledger
// forgot it (Prune, on a list that missed it a moment, archives its turns),
// then took it back with no state, and a live session with no state lists
// as running (enrich). Claude, idle at its prompt, says nothing more until
// it is sent something, so nothing set it right, and Stop only interrupted
// an agent with nothing to stop. What berthd follows of its log knows: the
// ledger is told so here.

// resyncLedger is called when the ledger has no state for a live session.
// A structured Claude session that is idle, its log read back and nothing
// asked, is said to be ready.
func (b *Box) resyncLedger(sess Session, st SessionState) {
	if sess.Driver != DriverClaude || st.State != "" || st.Turn != "" {
		return
	}
	d := b.claude()
	d.mu.Lock()
	c := d.convs[sess.Name]
	d.mu.Unlock()
	if c == nil {
		return
	}
	go c.resync()
}

// resync says Ready when the log shows Claude at rest and the ledger still
// has nothing for it. Before the log is read back it does nothing: follow
// reconciles then.
func (c *claudeConv) resync() {
	select {
	case <-c.caught:
	default:
		return
	}
	c.mu.Lock()
	idle := !c.busy && len(c.pending) == 0 && !c.exited && !c.gone
	c.mu.Unlock()
	if !idle || c.b.Turns == nil {
		return
	}
	if st, _ := c.b.Turns.State(c.name); st.State != "" || st.Turn != "" || !c.b.Turns.forgot(c.name) {
		return
	}
	c.event(adapters.Ready, nil, nil)
}

// forgot says whether the ledger let this session go (drop) and keeps its
// last turn: one with no state now was forgotten, not just started (a new
// session has no state either, until its first prompt starts).
func (t *Turns) forgot(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, g := range t.gone {
		if g.Session == name {
			return true
		}
	}
	return false
}

// afterInterrupt tells the ledger what the log says once Stop has been
// answered and Claude is at rest: a ledger still showing a turn Claude has
// ended, or nothing at all, is set right.
func (c *claudeConv) afterInterrupt() {
	go func() {
		c.reconcile()
		c.resync()
	}()
}
