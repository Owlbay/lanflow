package env

// TokensFor returns the colors of one appearance, for what is drawn outside a
// window: the tray's native menu. Read only, shared by all, and the same
// pointer each time, so that it can key a cache.
func TokensFor(dark, contrast bool) *TokenSet { return tokensFor(dark, contrast) }
