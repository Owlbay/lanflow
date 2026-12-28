package locate

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/netx"
	"lanflow/internal/platform/netinfo"
)

// direct fetches the trace over the physical interface, the socket bound
// to it so a TUN (ours or another client's) cannot capture the request:
// the user's own public endpoint. Without a physical interface, or when
// binding fails, it reports an error and never retries unbound, which
// would measure the proxy's exit instead.
func (l *locator) direct(ctx context.Context) (model.EndpointInfo, error) {
	if l.pastVPN != nil {
		return l.directPastVPN(ctx)
	}
	client, iface, err := l.directClient(ctx, probeTimeout)
	if errors.Is(err, netinfo.ErrNoPhysical) {
		return model.EndpointInfo{}, errors.New(i18n.T("找不到物理网卡，无法实测本机出口"))
	}
	if err != nil {
		return model.EndpointInfo{}, fmt.Errorf(i18n.T("找不到物理网卡，无法实测本机出口：%v"), err)
	}
	tr, err := Trace(ctx, client, l.traceURL)
	if err != nil {
		if errors.Is(err, netx.ErrBind) {
			return model.EndpointInfo{}, fmt.Errorf(i18n.T("无法绑定物理网卡 %s，未实测本机出口：%v"), iface, err)
		}
		return model.EndpointInfo{}, fmt.Errorf(i18n.T("经物理网卡 %s 获取本机出口信息失败：%v"), iface, err)
	}
	ep := l.own(tr)
	ep.BoundIface = iface
	return ep, nil
}

// directPastVPN is direct on a phone (MeasurePastVPN).
func (l *locator) directPastVPN(ctx context.Context) (model.EndpointInfo, error) {
	client, err := l.pastVPN(ctx, probeTimeout)
	if err != nil {
		return model.EndpointInfo{}, err
	}
	tr, traceErr := Trace(ctx, client, l.traceURL)
	// The VPN may have come up meanwhile: the address is then its exit's.
	if _, err := l.pastVPN(ctx, probeTimeout); err != nil {
		return model.EndpointInfo{}, err
	}
	if traceErr != nil {
		return model.EndpointInfo{}, fmt.Errorf(i18n.T("获取本机出口信息失败：%v"), traceErr)
	}
	ep := l.own(tr)
	ep.PastVPN = true
	return ep, nil
}

// own is the endpoint of the user's own that tr was fetched from.
func (l *locator) own(tr TraceResult) model.EndpointInfo {
	ep := l.resolve(tr.IP)
	// For the user's own location the colo is only trusted when it is in the
	// same country as the IP: traffic from places without a nearby PoP is
	// served from abroad (e.g. mainland China → LAX/HKG).
	if p, ok := geo.FromTrace(tr.Loc, tr.Colo); ok {
		if strings.EqualFold(p.Country, tr.Loc) || tr.Loc == "" {
			ep.Place = &p
		} else if ep.Place == nil {
			if c, ok := geo.Country(tr.Loc); ok {
				ep.Place = &c
			}
		}
	}
	return ep
}
