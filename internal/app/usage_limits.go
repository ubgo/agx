package app

import (
	"slices"

	"github.com/ubgo/agentio"

	"github.com/ubgo/agx/login"
)

// Which usage windows can block an account. Only the plan windows stop
// an agent answering when they are used up: the 5-hour session, a daily
// or a weekly window, all usage or per model. Every other window is
// shown but never blocks and never counts in what is left or against a
// pool cap: Claude's Extra usage (pay-as-you-go beyond the plan, whose
// "rejected" only means no more paid overage; agentio marks it
// agentio.WindowExtra) and any window kind agx does not know, whose
// length says nothing about when the agent stops. The rule is opt-in by
// class on top of agentio's marking, so a new vendor window can never
// take a healthy account out of a pool by itself.

// planClasses are the window classes (agentio.WindowClass names) that
// block when full or refused: short (the 5-hour session), day and week.
// A window of unknown length (Extra usage) or a month is not one.
func planClasses() []string {
	return []string{agentio.WindowShort.String(), agentio.WindowDay.String(), agentio.WindowWeek.String()}
}

// extraKind is the window kind (agentio.WindowKind name) of spending
// beyond the plan: Claude's Extra usage.
func extraKind() string { return agentio.WindowExtra.String() }

// planWindow reports a window of class c and kind k (an
// agentio.WindowKind name; "" in a cache entry an older agx wrote, read
// as a plan window like agentio's zero value) that can block an account:
// a plan window, not Extra usage, of a plan class.
func planWindow(c, k string) bool { return k != extraKind() && slices.Contains(planClasses(), c) }

// windowBlocks reports a plan window at its cap or refused by the vendor
// now ("rejected"). Any other window never blocks.
func windowBlocks(class, kind, status string, percent float64) bool {
	return planWindow(class, kind) && (percent >= percentFull || status == agentio.WindowRejected)
}

// accountFull reports an all-usage plan window that blocks: the account
// takes no request at all. A per-model window limits its model only
// (the pool checks it for the sessions of that model).
func accountFull(ws []UsageWindow) bool {
	for _, w := range ws {
		if w.Scope == "" && windowBlocks(w.Class, w.Kind, w.Status, w.Percent) {
			return true
		}
	}
	return false
}

// cachedAccountFull is accountFull for a cached entry's windows.
func cachedAccountFull(ws []login.UsageCacheWindow) bool {
	for _, w := range ws {
		if w.Scope == "" && windowBlocks(w.Class, w.Kind, w.Status, w.Percent) {
			return true
		}
	}
	return false
}

// cachedStatus is a cached entry's status for the rules: an answered
// entry (ok or limit-reached) is judged again by its windows, so an
// entry an older agx wrote as limit-reached because of its Extra usage
// window does not keep the member out until it ages; any other status
// (a failure, per-token) stands.
func cachedStatus(e login.UsageEntry) string {
	switch RowStatus(e.Status) {
	case StatusOK, StatusLimit:
		if len(e.Windows) == 0 {
			return e.Status
		}
		if cachedAccountFull(e.Windows) {
			return string(StatusLimit)
		}
		return string(StatusOK)
	}
	return e.Status
}
