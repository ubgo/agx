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
// "rejected" only means no more paid overage) and any window kind agx
// does not know, whose length says nothing about when the agent stops.
// The rule is opt-in by kind, so a new vendor window can never take a
// healthy account out of a pool by itself.

// planClasses are the window classes (agentio.WindowClass names) that
// block when full or refused: short (the 5-hour session), day and week.
// A window of unknown length (Extra usage) or a month is not one.
func planClasses() []string {
	return []string{agentio.WindowShort.String(), agentio.WindowDay.String(), agentio.WindowWeek.String()}
}

// planWindow reports a window of class c that can block an account.
func planWindow(c string) bool { return slices.Contains(planClasses(), c) }

// windowBlocks reports a plan window at its cap or refused by the vendor
// now ("rejected"). Any other window never blocks.
func windowBlocks(class, status string, percent float64) bool {
	return planWindow(class) && (percent >= percentFull || status == agentio.WindowRejected)
}

// accountFull reports an all-usage plan window that blocks: the account
// takes no request at all. A per-model window limits its model only
// (the pool checks it for the sessions of that model).
func accountFull(ws []UsageWindow) bool {
	for _, w := range ws {
		if w.Scope == "" && windowBlocks(w.Class, w.Status, w.Percent) {
			return true
		}
	}
	return false
}

// cachedAccountFull is accountFull for a cached entry's windows.
func cachedAccountFull(ws []login.UsageCacheWindow) bool {
	for _, w := range ws {
		if w.Scope == "" && windowBlocks(w.Class, w.Status, w.Percent) {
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

// Extra usage: Claude's pay-as-you-go spend beyond the plan. The usage
// endpoint names it kind extra_usage with this label; the probe headers
// name it "overage" and agentio (claude v0.1.4) keeps that raw id as its
// label, so agx gives it the endpoint's label. Follow-up: agentio's
// probe should label it itself, then labelOf keeps the vendor label.
const (
	extraUsageLabel   = "Extra usage"
	extraUsageKind    = "extra_usage"
	extraUsageProbeID = "overage"
)

// labelOf is a window's display label: the vendor's, except Extra usage
// from a probe, which gets the same label as from the usage endpoint.
func labelOf(w agentio.Window) string {
	if w.VendorKind == extraUsageKind || w.ID == extraUsageProbeID {
		return extraUsageLabel
	}
	return w.Label
}
