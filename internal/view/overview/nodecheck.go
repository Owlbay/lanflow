// Whether the node in use answers. The core connects without asking it, so
// 「已连接」 alone does not mean that websites open.

package overview

import (
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// nodeHealth is what the last latency test says of the node in use.
type nodeHealth uint8

const (
	nodeUnknown nodeHealth = iota // not tested, or the traffic goes through none
	nodeTesting
	nodeUp
	nodeDown // it did not answer
)

// nodeCheck is a node tested by itself, once for each start of the core; UI
// thread only.
type nodeCheck struct {
	node  string
	since time.Time // Status.StartedAt
}

// nodeInUse is the node the main group's traffic goes through, "" where there
// is none that could be tested.
func (p *Page) nodeInUse(st model.Status) string {
	if st.Mode == model.ModeDirect {
		return ""
	}
	px := p.e.API.Proxies()
	px.MainGroup = p.mainGroup(st)
	node, _ := mainNode(px)
	if _, ok := px.Proxies[node]; !ok || model.BuiltinProxy(node) {
		return ""
	}
	return node
}

// checkNode reports how the node in use is while apps' traffic goes through
// it, and has one without a result tested.
func (p *Page) checkNode(st model.Status) nodeHealth {
	if state, _ := p.conn(st); state != env.ConnOn {
		return nodeUnknown
	}
	node := p.nodeInUse(st)
	if node == "" {
		return nodeUnknown
	}
	switch n := p.e.API.Proxies().Proxies[node]; {
	case n.Testing:
		return nodeTesting
	case n.Delay > 0:
		return nodeUp
	case n.Delay < 0:
		return nodeDown
	}
	if now := (nodeCheck{node, st.StartedAt}); p.checked != now {
		p.checked = now
		p.testNode(node)
		return nodeTesting
	}
	return nodeUnknown
}

// testNode tests a node's latency. The result comes with Proxies.
func (p *Page) testNode(node string) {
	if node != "" {
		p.background(func() error { return p.e.API.TestProxyDelay(node) }, func(error) {})
	}
}

// testGroup tests the latency of every node of a group.
func (p *Page) testGroup(group string) {
	p.background(func() error { return p.e.API.TestGroupDelay(group) }, func(error) {})
}

// connText is the state in words with its color, as env.ToneOf takes it: that
// of a connection whose node does not answer says so.
func connText(state env.ConnState, health nodeHealth) (label, kind string) {
	if state == env.ConnOn && health == nodeDown {
		return i18n.T("已连接，但节点没有响应"), "orange"
	}
	return state.Label(), state.Kind()
}
