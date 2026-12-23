package ipquality

import (
	"slices"

	"lanflow/internal/model"
)

// Plan is what a run set out to collect beyond the sources themselves.
type Plan struct {
	// Lists are the IDs of the enabled lists that cover the family of the
	// primary address, expired ones included.
	Lists []string
	// Registry: registration and routing are enabled. A part that does not
	// apply is told by its status in ExitAddress.Registry (SourceSkipped).
	Registry bool
}

// Completeness counts the pieces of evidence obtained and planned
// (IPReport.Valid, Planned). Everything about an address refers to the
// primary one. What was planned but timed out, expired or lacks the field
// is planned only; what is turned off or does not apply counts in neither.
func Completeness(plan Plan, facts []model.SourceFact, addrs []model.ExitAddress) (valid, planned int) {
	count := func(ok bool) {
		planned++
		if ok {
			valid++
		}
	}
	count(len(addrs) > 0)
	for _, f := range facts {
		if f.Source != model.SourceIPQuery && f.Source != model.SourceIPPure || !applies(f.Status) {
			continue
		}
		count(f.Status == model.SourceOK && f.Score != nil)
	}
	if len(addrs) == 0 {
		return valid, planned // nothing to look anything up for
	}

	a := addrs[0]
	count(a.Place != nil)
	count(a.Local.ASN != "")
	count(a.Kind != model.IPKindUnknown)
	count(a.Region != model.RegionUnknown)
	for _, id := range plan.Lists {
		count(slices.Contains(a.ListsChecked, id))
	}
	if !plan.Registry {
		return valid, planned
	}
	r := a.Registry
	if r == nil {
		r = &model.Registry{RDAPStatus: model.SourcePending, RoutingStatus: model.SourcePending, PTRStatus: model.SourcePending}
	}
	if applies(r.RDAPStatus) {
		count(r.RDAPStatus == model.SourceOK)
	}
	if applies(r.RoutingStatus) {
		routed := r.RoutingStatus == model.SourceOK
		count(routed)
		// Skipped: there is no origin to validate. The status is what tells,
		// not the origins: those beyond the first few are never asked about,
		// and there are none either when the source gave no usable list.
		if !routed || r.RPKIStatus != model.SourceSkipped {
			count(routed && r.RPKIStatus == model.SourceOK)
		}
	}
	if applies(r.PTRStatus) {
		count(r.PTRStatus == model.SourceOK)
	}
	return valid, planned
}

// applies reports whether something with this status was planned at all.
func applies(status string) bool {
	return status != "" && status != model.SourceOff && status != model.SourceSkipped
}
