---
paths:
  - "internal/inference/**"
---

# `internal/inference`

- **A new chat provider embeds the `temperature` holder and sends the vendor's field only when it is set.** Keep no list of models that reject the parameter; the user leaves `llm.temperature` unset for those.
- **`OllamaProvider` adds a task prefix only when the model name after its last `/` starts with an entry in `embeddingPrefixConventions`.** Any other model silently gets no prefix, with no warning.
- **Changing what text or settings go into an embedding call also changes `embeddingFormat` in `internal/index/embed.go`.** Every saved embedding is then rebuilt on the next index build (`docs/arch/0038-embedding-format-saved-with-the-index.md`). Without it, a rebuild reuses the saved embedding of every unchanged ADR and nothing detects the stale index.
- **`GeminiProvider` pins the Gemini API to `v1`, but the genai docs and examples often show `v1beta`.** A request field or model that only `v1beta` serves passes the unit tests, whose fake server accepts any body, and fails only against the live API.
- **An `Asker` that retries reports how many times in `AskReply.Retries`, on failure too,** or `telemetry.Asker` counts fewer calls than were sent.
- **An `Asker` sends its key only when it was given one,** since `internal/cli` hands a node an empty key when its `base_url` isn't the key's origin (`docs/arch/0054-provider-keys-stay-with-their-provider.md`).
- **A new `Asker` makes its refused-key and too-large errors match `ErrKeyRejected` and `ErrInputTooLarge` with `errors.Is`** (`docs/arch/0055-asking-is-an-inference-role.md`). Without that, a revoked key is treated as an outage and `on_error: skip` sends every file to the LLM.
