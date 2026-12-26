# ADR 005 · Per-user backend credentials and a constrained model

Accepted.

**Problem and constraints.** Friends pay for their own usage. The browser must never retrieve a saved secret, and the provider must have no authority to edit a calendar.

**Alternatives.** Browser-only storage makes saved keys accessible to arbitrary page scripts. A shared server key cannot enforce individual billing. A hosted key service improves isolation but adds an external dependency and operational cost.

**Decision.** Use a versioned environment master key, authenticated encryption bound to owner and purpose and separate encrypted records. Return configuration booleans. Treat OpenAI as an intent interpreter. The deterministic engine and explicit confirmation govern every change.

**Trade-offs and failure modes.** Loss of the environment key prevents decryption. A compromised process can decrypt credentials. Provider downtime affects natural language, while Local and manual operations remain available. A retry may cost money.

**Revisit** before a public launch requiring hardware-backed secret storage or per-user usage budgets.
