// The tags of the connection card: the kind of the exit's address and how
// good it is.

package overview

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/ipquality"
	"lanflow/internal/locate"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// heroTag is a tag with what it is about, for its tooltip.
type heroTag struct{ text, kind, about string }

// exitTags are the tags of rt's exit. They need its measured address, and make
// no request of their own: the kind is what the last check of 检测 found, or
// else what the ASN database tells; the quality is known only from a check of
// this very address. What is not known, or disputed, has no tag.
func (p *Page) exitTags(rt *route) (out []heroTag) {
	if rt == nil || rt.Exit.Source != model.LocateProbe || rt.Exit.Exit.IP == "" {
		return nil
	}
	exit := rt.Exit.Exit
	kind := locate.Kind(exit.ASN, exit.ISP)
	quality, score, source := ipquality.QualityUnknown, 0, ""
	rep := p.e.API.Probe().IP[rt.Node]
	if i := slices.IndexFunc(rep.Addresses, func(a model.ExitAddress) bool { return a.IP == exit.IP }); i >= 0 && !rep.Running && rep.Stale == "" {
		kind = rep.Addresses[i].Kind
		quality, score, source = ipquality.QualityOf(rep, rep.Addresses[i])
	}
	switch kind {
	case model.IPKindUnknown, model.IPKindConflict, "":
	default:
		out = append(out, heroTag{env.IPKindText(kind), "gray", i18n.T("IP 类型")})
	}
	about := i18n.T("IP 质量")
	if source != "" {
		about = i18n.Tf("IP 质量 · %s 风险分 %d / 100", source, score)
	}
	switch quality {
	case ipquality.QualityGood:
		out = append(out, heroTag{i18n.T("优|IP 质量"), "green", about})
	case ipquality.QualityFair:
		out = append(out, heroTag{i18n.T("一般|IP 质量"), "orange", about})
	case ipquality.QualityPoor:
		out = append(out, heroTag{i18n.T("差|IP 质量"), "red", about})
	}
	return out
}

func drawTags(c *ui.Context, tags []heroTag) {
	for _, t := range tags {
		env.Tag(c, t.text, t.kind).Description(t.about).Tooltip(t.about)
	}
}
