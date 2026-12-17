//go:build !dev

package httpapi

// devAllowed is false in release builds: Config.Dev is ignored and Serve
// refuses --dev, so no release binary trusts another origin.
const devAllowed = false
