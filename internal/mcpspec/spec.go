// Package mcpspec carries connector metadata shared by the MCP stdio server and
// the desktop MCP status panel.
//
// It exists as a separate package because internal/mcp's tests instantiate
// internal/httpapi; if httpapi imported mcp directly, those tests would form an
// import cycle. The MCP tests assert that toolDefinitions() still matches these
// counts, so the two stay in sync.
package mcpspec

// Tool counts exposed by the B6/B4 connector, the first business-verb batch,
// the payments batch and the billing batch.
const (
	// ReadToolCount is the number of read-only tools (including generation
	// preflight, generated-document queries, property archive reads, payment
	// queries, the termination settlement preview, the billing rule /
	// contract billing / bill queries, and the asset revenue query).
	ReadToolCount = 22
	// WriteToolCount is the number of write tools (create/delete a field,
	// create party and contract draft, generate a contract PDF, import a
	// template, terminate or renew a contract, update/delete party and asset
	// archives, record payments/refunds and void receipts, update billing
	// rules and contract billing overrides, generate bills and void bills).
	// Six of them are destructive (destructiveHint=true): terminate, delete
	// field, delete party, delete asset, void receipt and void bill.
	// Signature capture, activation and bulk mutation are intentionally absent.
	WriteToolCount = 17
)
