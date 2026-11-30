// Package mcpspec carries connector metadata shared by the MCP stdio server and
// the desktop MCP status panel.
//
// It exists as a separate package because internal/mcp's tests instantiate
// internal/httpapi; if httpapi imported mcp directly, those tests would form an
// import cycle. The MCP tests assert that toolDefinitions() still matches these
// counts, so the two stay in sync.
package mcpspec

// Tool counts exposed by the B6/B4 connector and the first business-verb batch.
const (
	// ReadToolCount is the number of read-only tools (including generation
	// preflight, generated-document queries and property archive reads).
	ReadToolCount = 14
	// WriteToolCount is the number of write tools (create/delete a field,
	// create party and contract draft, generate a contract PDF, import a
	// template, terminate or renew a contract, and update/delete party and
	// asset archives). Four of them are destructive (destructiveHint=true):
	// terminate, delete field, delete party and delete asset. Signature
	// capture, activation and bulk mutation are intentionally absent.
	WriteToolCount = 12
)
