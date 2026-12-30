package remote

import (
	"container/list"
	"encoding/json"
	"reflect"
	"sync"

	"lanflow/internal/app"
	"lanflow/internal/rpc"
)

// The window reads the API on every frame (app.API: reads are cheap);
// over the local interface each read is a round trip, so the window's
// client keeps every read's result until a "changed" event of a topic the
// read depends on, and drops everything after an action (whose effect the
// events report a moment later).

const (
	lookupIPCap  = 2048
	iconCacheCap = 256
)

// topicReads lists the reads each topic invalidates. A read missing from
// every list is dropped on every event; staticReads are never dropped.
var topicReads = map[app.Topic][]string{
	app.TopicStatus:       {"Status", "TUNHelperInstalled", "CaptureStatus", "TailscaleReport", "TailscaleAuthKeySet", "AndroidBatteryStatus"},
	app.TopicNotice:       {"Status"}, // what a notice is about, before Status's own event
	app.TopicMessages:     {"Messages"},
	app.TopicTraffic:      {"Status", "TrafficHistory"},
	app.TopicMetrics:      {"Status"},
	app.TopicProxies:      {"Proxies", "ProxyProviders", "Status", "ManualNodes", "ProxyChains", "Unreadable"},
	app.TopicSubs:         {"Subscriptions", "EffectiveDNS", "EffectiveSniffer", "Status", "Proxies", "IconData", "OverrideList", "Overrides", "ManualNodes", "ProxyChains", "Unreadable", "ConfigSyncStatus"},
	app.TopicConns:        {"Connections", "ClosedConnections", "Status"},
	app.TopicLogs:         {"Logs", "AppLogs"},
	app.TopicRules:        {"Rules", "CustomRules", "RuleProviders", "Status", "ConfigSyncStatus"},
	app.TopicRuleHits:     {"Rules"},
	app.TopicExits:        {"ExitRoutes", "You"},
	app.TopicNet:          {"NetInfo", "Sites", "LeakCheck"},
	app.TopicSettings:     {"Settings", "Overrides", "OverrideList", "EffectiveDNS", "EffectiveSniffer", "WebDAVInfo", "HasWebDAVBackupPassphrase", "ConfigSyncStatus", "FeedbackInfo", "UIState", "GeoDataInfo", "ProbeLists", "ProbeHistory", "Status", "Proxies", "IconData", "CacheUsage", "CaptureStatus", "TailscaleReport", "TailscaleAuthKeySet", "AndroidBatteryStatus", "Unreadable"},
	app.TopicCoreDownload: {"CoreDownload"},
	app.TopicCores:        {"InstalledCores", "Status"},
	app.TopicProbe:        {"Probe", "ProbeLists", "ProbeHistory"},
	app.TopicStats:        {"TrafficStats"},
	app.TopicProcIcons:    {"ProcessIcon"},
	app.TopicCapture:      {"CaptureStatus", "CaptureFlows"},
	app.TopicPerms:        {"Permissions", "NotificationPermission", "AndroidChannelsOff", "Unreadable"},
}

var staticReads = map[string]bool{"ConfigDir": true, "LogDir": true, "ATrustReference": true, "LookupIP": true, "AppIcon": true}

// uncachedReads are reads with effects or that block (CaptureLeftoverRoots
// rescans the trust store and may emit TopicCapture). RefreshRules and
// RecheckPermissions only ask the service to look: what changed arrives as an
// event, so they always reach the service and leave the cache alone.
// SuggestPort looks at the ports of this moment.
var uncachedReads = map[string]bool{"RefreshRules": true, "TakeNotices": true, "TestMirrors": true, "CheckCaptureTarget": true, "CaptureLeftoverRoots": true, "SuggestPort": true, "RecheckPermissions": true}

var listedReads = func() map[string]bool {
	m := map[string]bool{}
	for _, ms := range topicReads {
		for _, x := range ms {
			m[x] = true
		}
	}
	return m
}()

// cacheable reports whether method is a read whose result may be kept.
func cacheable(method string) bool {
	if uncachedReads[method] {
		return false
	}
	m, ok := rpc.Lookup(method)
	return ok && !m.Agent && !m.Error && len(m.Results) > 0
}

func uncachedRead(method string) bool { return uncachedReads[method] }

type cacheEntry struct {
	method string
	vals   []reflect.Value
}

type cacheGen struct {
	reset    uint64
	clear    uint64
	method   uint64
	unlisted uint64
}

// readCache partitions entries by method name so 1 Hz topic invalidations
// are O(1) instead of scanning thousands of LookupIP / icon entries.
type readCache struct {
	mu          sync.Mutex
	resetGen    uint64
	clearGen    uint64
	unlistedGen uint64
	methGen     map[string]uint64
	byMethod    map[string]map[string]cacheEntry
	lookupCap   int
	lookupList  *list.List
	lookupElems map[string]*list.Element
}

func newReadCache() *readCache {
	return &readCache{
		methGen:     map[string]uint64{},
		byMethod:    map[string]map[string]cacheEntry{},
		lookupCap:   lookupIPCap,
		lookupList:  list.New(),
		lookupElems: map[string]*list.Element{},
	}
}

func cacheKey(method string, args []any) string {
	if len(args) == 0 {
		return method
	}
	if len(args) == 1 {
		if s, ok := args[0].(string); ok {
			return method + "\x00" + s
		}
	}
	b, _ := json.Marshal(args)
	return method + string(b)
}

func (c *readCache) genLocked(method string) cacheGen {
	if staticReads[method] {
		return cacheGen{reset: c.resetGen, method: c.methGen[method]}
	}
	if listedReads[method] {
		return cacheGen{reset: c.resetGen, clear: c.clearGen, method: c.methGen[method]}
	}
	return cacheGen{reset: c.resetGen, clear: c.clearGen, method: c.methGen[method], unlisted: c.unlistedGen}
}

// get fills outs from the cache.
func (c *readCache) get(method string, args []any, outs []any) bool {
	if !cacheable(method) {
		return false
	}
	key := cacheKey(method, args)
	c.mu.Lock()
	var e cacheEntry
	var ok bool
	if mm := c.byMethod[method]; mm != nil {
		e, ok = mm[key]
	}
	if ok && len(e.vals) == len(outs) && method == "LookupIP" {
		if elem, exists := c.lookupElems[key]; exists {
			c.lookupList.MoveToFront(elem)
		}
	}
	c.mu.Unlock()
	if !ok || len(e.vals) != len(outs) {
		return false
	}
	for i, o := range outs {
		reflect.ValueOf(o).Elem().Set(copyTop(e.vals[i]))
	}
	return true
}

// generation is read before a call; putAt stores only when nothing invalidated
// that method meanwhile.
func (c *readCache) generation(method string) cacheGen {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.genLocked(method)
}

func (c *readCache) putAt(gen cacheGen, method string, args []any, outs []any) {
	vals := make([]reflect.Value, len(outs))
	for i, o := range outs {
		vals[i] = copyTop(reflect.ValueOf(o).Elem())
	}
	key := cacheKey(method, args)
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.genLocked(method) {
		return
	}
	mm := c.byMethod[method]
	if mm == nil {
		mm = map[string]cacheEntry{}
		c.byMethod[method] = mm
	}
	mm[key] = cacheEntry{method: method, vals: vals}
	if method == "LookupIP" {
		c.touchLookupLocked(key)
	} else if method == "ProcessIcon" || method == "IconData" || method == "AppIcon" {
		c.pruneMethodLocked(mm, iconCacheCap)
	}
}

func (c *readCache) pruneMethodLocked(mm map[string]cacheEntry, capLimit int) {
	if len(mm) <= capLimit {
		return
	}
	for k := range mm {
		delete(mm, k)
		if len(mm) <= capLimit/2 {
			break
		}
	}
}

func (c *readCache) touchLookupLocked(key string) {
	if elem, ok := c.lookupElems[key]; ok {
		c.lookupList.MoveToFront(elem)
		return
	}
	elem := c.lookupList.PushFront(key)
	c.lookupElems[key] = elem
	capLimit := c.lookupCap
	if capLimit <= 0 {
		capLimit = lookupIPCap
	}
	mm := c.byMethod["LookupIP"]
	for c.lookupList.Len() > capLimit {
		back := c.lookupList.Back()
		if back == nil {
			break
		}
		evicted := back.Value.(string)
		c.lookupList.Remove(back)
		delete(c.lookupElems, evicted)
		if mm != nil {
			delete(mm, evicted)
		}
	}
}

// actionTopics maps frequent mutating API calls to the topics they affect so
// calling an action invalidates only the relevant reads instead of nuking the
// entire client cache (which would stall the next UI frame on 17+ cold RPCs).
// Actions not listed here fall back to clear().
var actionTopics = map[string][]app.Topic{
	"LookForICloud":           {app.TopicSettings},
	"SelectProxy":             {app.TopicProxies, app.TopicExits, app.TopicStatus},
	"UnfixProxy":              {app.TopicProxies, app.TopicExits, app.TopicStatus},
	"TestDelay":               {app.TopicProxies},
	"TestGroupDelays":         {app.TopicProxies},
	"TestAllDelays":           {app.TopicProxies},
	"CancelDelayTests":        {app.TopicProxies},
	"UpdateProxyProvider":     {app.TopicProxies},
	"UpdateAllProxyProviders": {app.TopicProxies},
	"HealthCheckProvider":     {app.TopicProxies},
	"SetMode":                 {app.TopicStatus, app.TopicSettings, app.TopicExits},
	"SetSystemProxy":          {app.TopicStatus, app.TopicSettings},
	"SetTUN":                  {app.TopicStatus, app.TopicSettings},
	"CloseConnection":         {app.TopicConns, app.TopicStatus},
	"CloseAllConnections":     {app.TopicConns, app.TopicStatus},
	"ClearLogs":               {app.TopicLogs},
	"ClearCaptureFlows":       {app.TopicCapture},
	"SetCaptureRecording":     {app.TopicCapture},
	"ExtendCapture":           {app.TopicCapture},
	"DismissProxyHint":        {app.TopicStatus},
	"FlushDNSCache":           {app.TopicNet},
	"FlushFakeIPCache":        {app.TopicNet},
	"TestSites":               {app.TopicNet},
	"RefreshNet":              {app.TopicNet},
	"RunLeakCheck":            {app.TopicNet},
	"ProbeExit":               {app.TopicExits, app.TopicProbe},
	"ProbeIP":                 {app.TopicProbe},
	"ProbeUnlock":             {app.TopicProbe},
	"ProbeAll":                {app.TopicProbe, app.TopicNet},
	"StopProbe":               {app.TopicProbe, app.TopicNet},
	"ProbeStability":          {app.TopicProbe},
	"ProbeReach":              {app.TopicProbe},
	"ClearProbeHistory":       {app.TopicProbe},
	"UpdateProbeLists":        {app.TopicProbe},
	"UpdateGeoData":           {app.TopicSettings},
	"ResetTrafficStats":       {app.TopicStats},
	"SaveCustomRule":          {app.TopicRules, app.TopicStatus},
	"DeleteCustomRule":        {app.TopicRules, app.TopicStatus},
	"SetCustomRuleEnabled":    {app.TopicRules, app.TopicStatus},
	"SetRuleEnabled":          {app.TopicRules, app.TopicStatus},
	"MoveCustomRule":          {app.TopicRules},
	"OptimizeCustomRules":     {app.TopicRules, app.TopicStatus},
	"UpdateRuleProvider":      {app.TopicRules},
	"UpdateAllRuleProviders":  {app.TopicRules},
	"SaveManualNode":          {app.TopicProxies, app.TopicSubs, app.TopicStatus},
	"DeleteManualNode":        {app.TopicProxies, app.TopicSubs, app.TopicStatus},
	"SaveProxyChain":          {app.TopicProxies, app.TopicSubs, app.TopicStatus},
	"DeleteProxyChain":        {app.TopicProxies, app.TopicSubs, app.TopicStatus},
	"SaveOverride":            {app.TopicSettings, app.TopicSubs, app.TopicRules, app.TopicProxies},
	"SaveOverrideEntry":       {app.TopicSettings, app.TopicSubs, app.TopicRules, app.TopicProxies},
	"DeleteOverride":          {app.TopicSettings, app.TopicSubs, app.TopicRules, app.TopicProxies},
	"SetOverrideEnabled":      {app.TopicSettings, app.TopicSubs, app.TopicRules, app.TopicProxies},
	"SetSubOverrides":         {app.TopicSettings, app.TopicSubs, app.TopicRules, app.TopicProxies},
	"PatchUIState":            {app.TopicSettings},
	"ReadMessages":            {app.TopicMessages},
	"IgnoreMessage":           {app.TopicMessages},
	"ClearMessages":           {app.TopicMessages},
	"RestoreMessages":         {app.TopicMessages},
	"KeepMessage":             {app.TopicMessages},

	"RequestPermissions":     {app.TopicPerms, app.TopicStatus, app.TopicSettings, app.TopicSubs, app.TopicProxies}, // the keychain opens links and passwords
	"NewLocalKey":            {app.TopicPerms, app.TopicStatus, app.TopicSettings, app.TopicSubs, app.TopicProxies},
	"RunPermissionOp":        {app.TopicPerms, app.TopicStatus, app.TopicCapture},
	"SwitchCore":             {app.TopicPerms, app.TopicStatus, app.TopicSettings, app.TopicCores, app.TopicCoreDownload},
	"CancelPermission":       {app.TopicPerms},
	"OpenPermissionSettings": {app.TopicPerms},
}

// invalidate drops the reads that depend on t and those depending on no
// topic in particular.
func (c *readCache) invalidate(t app.Topic) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.invalidateLocked(t)
}

func (c *readCache) invalidateLocked(t app.Topic) {
	for _, m := range topicReads[t] {
		if m == "ProcessIcon" && t == app.TopicProcIcons {
			// Only evict negative (nil/empty) ProcessIcon misses so already-loaded
			// icons stay cached when a single new icon arrives.
			if mm := c.byMethod["ProcessIcon"]; len(mm) > 0 {
				for k, e := range mm {
					if len(e.vals) == 0 || !e.vals[0].IsValid() || (e.vals[0].Kind() == reflect.Slice && e.vals[0].Len() == 0) {
						delete(mm, k)
					}
				}
				c.methGen["ProcessIcon"]++
			}
			continue
		}
		c.methGen[m]++
		delete(c.byMethod, m)
	}
	// fetchIcon emits TopicProxies when an icon finishes downloading: evict
	// negative IconData misses so newly downloaded icons appear immediately
	// while keeping already-loaded icons cached across 10s delay ticks.
	if t == app.TopicProxies {
		if mm := c.byMethod["IconData"]; len(mm) > 0 {
			for k, e := range mm {
				if len(e.vals) >= 2 && e.vals[1].Kind() == reflect.Bool && !e.vals[1].Bool() {
					delete(mm, k)
				}
			}
			c.methGen["IconData"]++
		}
	}
	c.unlistedGen++
	for method := range c.byMethod {
		if !listedReads[method] && !staticReads[method] {
			delete(c.byMethod, method)
		}
	}
}

// invalidateAction drops only the reads affected by action method, falling
// back to clear() for actions without an explicit topic mapping.
func (c *readCache) invalidateAction(method string) {
	topics, ok := actionTopics[method]
	if !ok {
		c.clear()
		return
	}
	c.mu.Lock()
	for _, t := range topics {
		c.invalidateLocked(t)
	}
	c.mu.Unlock()
}

// drop forgets every result of method.
func (c *readCache) drop(method string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.methGen[method]++
	delete(c.byMethod, method)
	if method == "LookupIP" {
		c.lookupList.Init()
		clear(c.lookupElems)
	}
}

// clear forgets everything but the static reads.
func (c *readCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clearGen++
	for method := range c.byMethod {
		if !staticReads[method] {
			delete(c.byMethod, method)
		}
	}
}

// reset forgets everything (a new connection: maybe a new service).
func (c *readCache) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.resetGen++
	clear(c.byMethod)
	c.lookupList.Init()
	clear(c.lookupElems)
}

var byteSliceType = reflect.TypeFor[[]byte]()

// copyTop copies a slice's backing array, so that a view sorting the list
// it was given in place does not change the cached one. Immutable []byte
// blobs (PNG icons) are returned directly without copying.
func copyTop(v reflect.Value) reflect.Value {
	if v.Kind() != reflect.Slice || v.IsNil() || v.Type() == byteSliceType {
		return v
	}
	out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
	reflect.Copy(out, v)
	return out
}
