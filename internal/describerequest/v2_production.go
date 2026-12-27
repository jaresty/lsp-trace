package describerequest

import ()

const variantESchema = `{"verdict":"COMPLETE|ABSTAINED","target_role":"string","consumer_need":{"status":"RESOLVED|UNRESOLVED","value":"string; empty exactly when UNRESOLVED"},"provided_behavior":{"value":"string","consumer_relative":true|false},"boundary_contribution":"string","limitations":["zero to eight strings"]}`

const variantEGuard = "Use only the packet. Never invent or name mechanical identity, consumer identity, ownership, product purpose, runtime use, canonical feature identity, value, or completeness. Host admissible evidence handles grounding. citation_suggestions is optional, non-authoritative, and not required. Output JSON only; no markdown or explanation."

// VariantEPromptPrefix is the exact task-first Variant E evaluation prompt before packet bytes.
// Variant E is an experimental operational baseline, not a semantic winner.
const VariantEPromptPrefix = "Task: describe what C1 provides, the semantic need it serves if resolved, and its one-layer boundary contribution; derive each value from this packet, never copy generic wording. Exact JSON schema: " + variantESchema + " " + variantEGuard + "\n\nPACKET:\n"
