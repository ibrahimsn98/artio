//go:build dev

package httpapi

// devAllowed is true in dev builds (-tags dev): Config.Dev adds the Vite dev
// server (localhost:5173) to the Host and Origin allowlists, and Serve
// accepts --dev, which prints a second single-use login link for the Vite
// URL. A session is still required.
const devAllowed = true
