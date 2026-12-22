package parcelbilling

import _ "embed"

//go:embed invoice-audit.loom
var auditFormula string

//go:embed invoice-audit.input.json
var auditInputs string

// InvoiceAuditFixture returns the editable stock formula and synthetic invoice.
func InvoiceAuditFixture() (string, string) { return auditFormula, auditInputs }
