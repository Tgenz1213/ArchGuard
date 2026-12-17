# ArchGuard (Architectural Drift Detector)

ArchGuard is a CLI tool designed to prevent "architectural drift" by verifying code changes against established Architectural Decision Records (ADRs). It is a semantic compliance engine that uses LLMs (via Ollama) to reason about whether your code changes violate the rules of specific ADRs.

[![Go Report Card](https://goreportcard.com/badge/github.com/tgenz1213/archguard)](https://goreportcard.com/report/github.com/tgenz1213/archguard)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

## 🔍 See it in Action

ArchGuard sits between your code and your commit. When it detects code that violates your Architectural Decision Records (ADRs), it alerts you before the drift merges.

```text
$ archguard check --staged
internal/db/conn.js
  [VIOLATION] Use Golang for Backend Services [Line 1]
    Reasoning: The file uses '.js' extension and contains JavaScript code, which violates the mandatory requirement to use Go for all backend logic.
    Code: const express = require('express');
```

## ⚡ Quick Start

### 1. Prerequisites

- **Go**: the version [`go.mod`](go.mod) declares. [Download Go](https://go.dev/dl/)
- **Ollama**: [Download Ollama](https://ollama.com/)

### 2. Setup Models

Start Ollama and pull the required models:

```bash
ollama serve
# In a new terminal:
ollama pull llama3.2
ollama pull nomic-embed-text
```

### 3. Install

#### Quick Install

```bash
go install github.com/tgenz1213/archguard/cmd/archguard@latest
```

#### Build

```bash
git clone https://github.com/tgenz1213/archguard.git
cd archguard
go install ./cmd/archguard
```

### 4. Initialize & Run

Set up ArchGuard in your project:

```bash
archguard init
```

This interactive command will:

- Create `archguard.yaml` with defaults
- Set up the ADR directory (default: `./docs/arch`)
- Optionally add an ADR template to get started
- Create `.archguard/` for caching

Then index your ADRs and check for drift:

```bash
archguard index
archguard check --staged
```

---

## 🔒 Privacy & Data Flow

ArchGuard is designed with a "Local First" mentality.

- **Local Analysis**: When using the `ollama` provider, no code or documentation leaves your machine. All embeddings and analysis are performed locally.
- **Cloud Analysis**: When using `openai`, only the relevant code snippets and ADR text required for the specific audit are sent to OpenAI's API.

---

## 🛠️ Configuration

ArchGuard is configured via `archguard.yaml` in the root of your repository, or the file `check` and `index` are given with `--config`.

```yaml
version: "1"

llm:
  provider: "ollama" # or "openai", "gemini" (Gemini chat and embedding models must be served by its stable v1 API, which leaves out the "-latest" aliases and v1beta-only preview models)
  model: "llama3.2"
  base_url: "http://localhost:11434"
  max_tokens: 8000
  temperature: 0.0 # Optional; ollama, openai, gemini and claude all send it, unset sends nothing. Omit it for models that reject it (e.g. OpenAI reasoning models).
  # system_prompt: "..." # optional; fully replaces ArchGuard's default judgment
  #   instructions (literal-contradiction, no-inference rules). When set, it is
  #   the only source of judgment behavior sent to the LLM.
  # cost_per_1k_input_tokens: 0.003 # Optional, with cost_per_1k_output_tokens; see Token Usage and Cost
  # cost_per_1k_output_tokens: 0.015

vector_store:
  provider: "ollama"
  model: "nomic-embed-text"
  embedding_dim: 768
  similarity_threshold: 0.6 # Depends on the embedding model: 0.6 suits nomic-embed-text (see Choosing similarity_threshold below). An ADR's frontmatter can override it
  connection_string: "" # e.g. postgres://user:pass@localhost:5432/archguard
  embedding_concurrency: 5
  # cost_per_1k_tokens: 0.00002 # Optional; see Token Usage and Cost

analysis:
  adr_path: "./docs/arch"
  adr_id_pattern: '^([^-]+)' # Optional: regex that extracts an ADR's ID from its filename; this one is the default (text before the first hyphen)
  frontmatter_mappings: # Optional: read a field from a different frontmatter key; each value shown is the default
    title: "title"
    status: "status"
    scope: "scope" # e.g. "applies_to" if your ADRs use that key
    similarity_threshold: "similarity_threshold"
    rules: "rules"
  rules_heading: "Rules" # Optional: the ADR body section whose bullets are read as screening rules; this is the default
  # included_headers: ["Decision", "Rules"] # Optional: embed only these ADR sections; see Embedded Sections
  # excluded_headers: ["Context"] # Optional: embed every ADR section but these; ignored when included_headers is set
  pipeline: # Required by check: the nodes that choose which ADRs the LLM judges, in order; see The Pipeline
    - name: shortlist
      job: rank
      with: cosine
      threshold: 0.6 # Optional: minimum score; defaults to vector_store.similarity_threshold
      top_k: 3 # Optional: maximum ADRs kept; defaults to max_relevant_adrs (3 when unset)
      on_error: skip # Optional: "skip" (default) skips the file when the node fails; "fail" fails the check

    # - name: breaks-a-rule # Optional: screen with a System One model before the LLM; see Asking System One models
    #   job: ask
    #   with: system-one
    #   preset: breaks-a-rule
    #   base_url: "https://api.typesafe.ai" # Optional: overrides system_one.base_url for this node
    #   model: "jev-latest" # Optional: overrides system_one.model
    #   timeout: 60s # Optional: overrides system_one.timeout

    - name: judge
      job: judge
      with: llm
  accepted_statuses: ["Accepted", "Active"] # Use ["*"] to include all statuses
  exclude_patterns:
    - "**/*_test.go"
    - "vendor/**"
    - "go.sum"
    - "README.md"
  
  # Optional Confluence Integration
  confluence:
    enabled: false
    domain: "yourcompany.atlassian.net"
    space_id: "ARCH"
    username: "user@yourcompany.com"
    token: "ATATT3x..."
  max_concurrency: 5 # Number of files analyzed in parallel
```

The optional `analysis` settings above are explained in their own sections below: [The Pipeline](#the-pipeline), [ADR IDs](#adr-format) (`adr_id_pattern`), [Frontmatter Field Mappings](#adr-format) (`frontmatter_mappings`), [Screening Rules](#screening-rules) (`rules_heading`), and [Embedded Sections](#embedded-sections) (`included_headers`, `excluded_headers`).

### Supported Statuses
You can filter ADRs by their status (e.g. `["Accepted"]`). If you want ArchGuard to evaluate against *all* ADRs regardless of status, use `["*"]`.

### Confluence Integration
ArchGuard can natively pull your ADRs from Atlassian Confluence using the Confluence REST API v2. To use it:
1. Enable `confluence` in your `archguard.yaml`.
2. Provide your Confluence `domain` (e.g. `yourcompany.atlassian.net`), the `space_id` where the ADRs live, your `username`, and an API `token`.
3. ArchGuard will crawl the specified space and evaluate your codebase against all pages matching your `accepted_statuses`.

### Choosing `similarity_threshold`

`vector_store.similarity_threshold` is the lowest cosine similarity an ADR can score against a changed file and still be judged. Scores depend on the embedding model, so a value that works for one model can drop almost every ADR with another. Set it for the model you use.

Measured on this repository: 30 ADRs against the files changed in 60 commits, with 16 of those changes labeled by hand with the ADRs that apply ([#295](https://github.com/Tgenz1213/ArchGuard/issues/295), [#311](https://github.com/Tgenz1213/ArchGuard/issues/311)):

| Embedding model | Best ADR score per Go file (10th to 90th percentile) | Start at |
|---|---|---|
| Ollama `nomic-embed-text` | 0.69 to 0.79 | `0.6` |
| Gemini `gemini-embedding-2` | 0.68 to 0.81 | `0.55` |
| OpenAI `text-embedding-3-small` | 0.44 to 0.69 | `0.3` |
| Voyage `voyage-4` | 0.56 to 0.76 | `0.4` |

At those values nearly every Go file reaches the model and `analysis.max_relevant_adrs` does the selecting. At `0.75`, 46% (Gemini) to 99% (OpenAI) of the Go files had no ADR above the threshold, and at most 37% of the ADRs that applied were judged. Raising `max_relevant_adrs` from 3 to 6 judged more of the ADRs that applied (nomic: 67% to 85%; Gemini: 81% to 93%; OpenAI: 78% to 81%; Voyage: 78% to 93%), at up to twice the LLM calls. Other models, such as `text-embedding-3-large`, have not been measured; find a value as below.

To find a value, run `archguard check --debug --debug-rejected` on a few typical changes. Each file lists the ADRs it kept and those `Below threshold`, with their scores. Set the threshold just below the scores of the ADRs you expect to apply, and let `max_relevant_adrs` bound the cost.

- **Too high:** the report's coverage line counts files whose candidates all scored below the threshold, or the run says no file was checked against an ADR.
- **Too low:** nearly every file is judged against `max_relevant_adrs` ADRs, including ADRs unrelated to the change, so a run makes more LLM calls for little gain.

An ADR can set its own `similarity_threshold` in frontmatter (see [ADR Format](#adr-format)).

### The Pipeline

For each changed file, ArchGuard picks which of the ADRs whose `scope` matches it the LLM judges. `analysis.pipeline` lists the steps that do that, called nodes, in the order they run; each node gets only the ADRs the node above it kept. `archguard init` writes this default:

```yaml
analysis:
  pipeline:
    - name: shortlist
      job: rank
      with: cosine

    - name: judge
      job: judge
      with: llm
```

It ranks the candidates by cosine similarity, keeps those at or above `vector_store.similarity_threshold`, and the LLM judges the top `analysis.max_relevant_adrs` (default 3).

Each node has a `name`, a `job` and a runner in `with`. The name is what `--debug`, warnings and the JSON report call the node: letters, digits, `-` and `_`, at most 64 characters, and unique in the pipeline.

| `job` | `with` | What it does | Settings |
|---|---|---|---|
| `rank` | `cosine` | Keeps the ADRs whose embedding similarity is at or above `threshold`, best first, at most `top_k`. | `threshold`, `top_k`, `on_error` |
| `ask` | `system-one` | Asks a System One model, such as hosted Jev or a local Kev, a question about each rule of each ADR, or about each ADR, and keeps the ADRs that pass (see [Asking System One models](#asking-system-one-models)). | `preset`, or `type`, `for_each` and `instructions` (and `criteria` for `choice` and `score`); `keep`, `base_url`, `model`, `timeout`, `on_error` |
| `judge` | `llm` | Judges each ADR that is left and reports the violations, with the `llm` block or the node's own (see [A second LLM](#a-second-llm)). | `llm` |
| `suggest` | `llm` | Under `--suggest-fixes`, writes the fix suggestions, with the `llm` block or the node's own (see [A second LLM](#a-second-llm)). | `llm` |

The first node is a `rank` node, or an `ask` node with `for_each: adr` and a `keep.top_k` (such as `preset: governs`), so the candidates are narrowed before anything else asks about them, and the pipeline ends with its one `judge` node, followed by at most one `suggest` node. On a `rank` node:

- `threshold`: the minimum score, from 0 to 1. Unset, it is `vector_store.similarity_threshold`. An ADR's own `similarity_threshold` frontmatter overrides it for that ADR, so it is a default for ADRs that don't set their own, not a hard floor.
- `top_k`: the maximum number of ADRs kept, a positive integer. Unset, it is `analysis.max_relevant_adrs` (3 when unset).
- `on_error`: what happens when the node fails, `skip` or `fail` (see [When a node fails](#when-a-node-fails)). Unset behaves as `skip`.

A second `rank` node takes the same settings and fallbacks. Every `rank` node re-scores the same candidates, so a second one can only tighten `threshold` or `top_k`, and costs one extra embedding call per file.

`check` needs the pipeline. A config without one, a node with a setting its job doesn't take, an unknown `job`, runner or preset, an out-of-range `threshold`, a non-positive `top_k`, an `on_error` other than `skip` or `fail`, a bad `system_one` setting, a missing System One key for a node on the key's server, a System One key that would go over plain `http` to another machine, or a pipeline in the wrong order stops `archguard check` at startup with exit code 3 and a message naming the node and the setting. Other commands, such as `index`, don't read the pipeline.

#### Upgrading from the `rank`, `rerank` and `pre_judge` mapping

A config written for an older release has `analysis.pipeline` as a mapping of `rank`, `rerank` and `pre_judge` keys. `check` rejects that shape with exit code 3 and shows the default pipeline to paste. Run `archguard init` (or `archguard init --config <path>` for another config file) to fix it: it asks once, then replaces `analysis.pipeline` with the default list and leaves every other line of the file as it was. It prints the lines it removed, so a tuned `threshold`, `top_k` or `on_error` can be set again on the new `shortlist` node, and a `pre_judge` screen added back as an `ask` node (see [Asking System One models](#asking-system-one-models)). If it can't make the edit safely, for example because `analysis` is written in flow style or uses anchors, it changes nothing and says so. The GitHub Action reads the same config, so update it before the Action's next run.

#### Asking System One models

An `ask` node with `with: system-one` sends each file to a server that speaks [TypeSafe's System One API](https://api.typesafe.ai/openapi.json) before any LLM judgment. That is [TypeSafe's hosted Jev](https://docs.typesafe.ai/api) by default, or a server you run yourself, such as [Kev](https://github.com/jaredpalmer/kev). The model answers yes/no questions with a probability; it can also [choose between named options or rate on a scale](#choice-and-score-questions). With the preset below, for each file, it is asked one question per [screening rule](#screening-rules) of every candidate ADR that has rules: does this code break the rule? An ADR whose likeliest-broken rule scores at or above `keep.threshold` goes on to LLM judgment; the rest are dropped without an LLM call. The model gives no reasoning, so every reported violation still comes from the LLM, with its reasoning and quoted code.

```yaml
system_one: # Optional; these are the defaults. A node's own base_url, model or timeout overrides each one
  base_url: https://api.typesafe.ai # Hosted Jev
  model: jev-latest
  timeout: 60s # For each call

analysis:
  pipeline:
    - name: shortlist
      job: rank
      with: cosine

    - name: breaks-a-rule
      job: ask
      with: system-one
      preset: breaks-a-rule

    - name: judge
      job: judge
      with: llm
```

- **`base_url`** is an `http` or `https` URL with no user, query or fragment. It may have a path, for a server behind a prefix; a trailing slash is dropped, and requests go to `<base_url>/v1/systemone`. A bad `base_url` or `timeout` stops `archguard check` at startup with exit code 3 and names the node or the block.
- **`with: jev` or a `jev:` block** stops `archguard check` with exit code 3 and names `with: system-one` or `system_one:`, the names to use.

**Running Kev locally.** Kev is a family of open-weight decision models whose server speaks the same API, so the check needs no network:

```bash
git clone --branch kev-1.0 https://github.com/jaredpalmer/kev.git && cd kev
uv sync --extra serve
uv run --extra serve python -m kev.serve --run jaredpalmer/kev-4b --port 8009
```

Kev needs Python 3.12 or 3.13 and [uv](https://docs.astral.sh/uv/); its README has the details.

```yaml
system_one:
  base_url: http://127.0.0.1:8009
  timeout: 5m # A laptop answers much more slowly than hosted Jev
```

- **Kev ignores `model`** and answers with the checkpoint it was started with.
- **Kev's 0.8B, 4B and 9B models are validated only up to 8,192 tokens,** the 27B up to 65,536. Kev refuses a longer file, and that refusal is handled like any file over the model's limit (see below). A Kev started with `KEV_TRUNCATE_STATES=1` reads only the start of a long file instead; ArchGuard never keeps an answer about half a file, so it handles that answer the same way.
- **Kev needs no key** unless it was started with `KEV_API_KEY` (see the key below).

- **The question.** `preset: breaks-a-rule` asks `Does this code break the following rule? {rule}` with a `keep.threshold` of `0.3`. Without a preset, set all of `type`, `for_each: rule` and `instructions`, which must contain `{rule}`; `{rule}` is replaced by the rule and its examples. `type` is `noul` (a yes/no question), `choice` or `score` (see [Choice and score questions](#choice-and-score-questions)). Setting `type`, `for_each`, `instructions` or `criteria` beside a preset is an error.
- **Asking about each ADR.** With `for_each: adr`, the model is asked one question per candidate ADR instead of per rule, in one call per file (two under `--since`, one per side). The model reads the file, as it does per rule, and each question carries one candidate ADR's text. `instructions` must contain `{adr}`, which is replaced by that text, and can't contain `{rule}`; with `for_each: rule`, `{rule}` is required and `{adr}` isn't allowed. Neither allows `{code}`: the file is what every question is about, so write "this code". An ADR scores its answer, the higher of the two sides under `--since`, and the node keeps the ADRs at or above `keep.threshold`, best first, at most `keep.top_k`, so it can rerank as well as filter. ADRs without rules are asked about too.
- **`preset: governs`** asks `Is this code governed by the following decision? {adr}` per ADR, with a `keep.threshold` of `0.5` and a `keep.top_k` of `3`. `keep`, `base_url`, `model`, `timeout` and `on_error` can be set beside it. Put it after a wide shortlist, for example a `rank` node with `top_k: 10`, so the model reranks what cosine similarity found.
- **A first `ask` node defaults to `on_error: fail`,** and `on_error: skip` on it is an error, since passing every candidate on would send every ADR whose scope matches to the LLM. A later `ask` node defaults to `skip`.
- **Every candidate ADR is asked about in one call.** The ADRs count against the model's question budget (see below), not the file's, so a shortlist of about ten ADRs fits easily. As the first node, it gets every ADR whose scope matches the file, so use it first only when few ADRs match each file.
- **A file with no text** is governed by no ADR, so a `for_each: adr` node keeps none of its candidates.
- **A yes must mean the ADR is worth judging.** With `for_each: rule`, an ADR scores its highest answer across its rules, and the node keeps it when that score is at or above `keep.threshold`. Nothing checks which way your question points. A question like `Does this code follow the rule? {rule}` turns the node around: it keeps an ADR whenever the code follows any one of its rules, and drops it, with no error, when the code breaks every rule it has. Ask whether the code breaks or may break the rule.
- **`keep`** on a `noul` question takes `threshold`, the lowest probability of yes that keeps an ADR, and an optional `top_k`. `keep.threshold` is required without a preset. Start low: on this repository's ADRs, a broken rule scored as low as 0.63 in a large file while compliant code scored about 0.13, so `0.3` keeps recall high; tune from there with `--debug`. Unset, `top_k` keeps every ADR that clears the threshold.
- **File content goes to the server.** With hosted Jev, that is TypeSafe. The model receives what the LLM would judge. When that is a diff, under `--since` or for an oversized file, it is asked about the code before the change (its unchanged and removed lines) and after it (its unchanged and added lines), each as plain text without `+`/`-` markers, in two calls. An ADR that clears the threshold on either side is kept, so removing code a rule requires is still caught. A side that doesn't exist, such as the before side of a new file, isn't sent.
- **The API key** is read from the `ARCHGUARD_SYSTEM_ONE_API_KEY` environment variable, never from `archguard.yaml`. A node whose server is the key's origin (below) needs it, so with hosted Jev a missing key stops `archguard check` at startup with exit code 3; any other server, such as a local Kev with no key, runs without it. `archguard index` doesn't read it.
- **The key goes to one server only:** hosted Jev's origin, `https://api.typesafe.ai`, unless `ARCHGUARD_SYSTEM_ONE_KEY_ORIGIN` names another origin, such as `http://127.0.0.1:8009` for a Kev started with `KEV_API_KEY`. An origin is a scheme, host and port together, so a node whose `base_url` has a different one sends no key. The origin comes from the environment, never from `archguard.yaml` or a `.env` file, so a pull request that edits the config or adds a `.env` can't send a CI secret somewhere else. A `.env` that sets it gets a warning and is ignored for that variable. `ARCHGUARD_SYSTEM_ONE_KEY_ORIGIN` must be an `http` or `https` origin with no path, and a key set for a plain-`http` origin that isn't this machine (`localhost`, `127.0.0.0/8` or `::1`) stops `archguard check` at startup with exit code 3.
- **ADRs without rules pass through a `for_each: rule` node unchanged,** and never count against its `top_k`. `--debug` lists them as `Kept: <title> (not scored by this node)`.
- **A redirect is a failure** that names where it pointed. The server's answer must come from its own `base_url`, so the key never follows a redirect to another server; set `base_url` to the URL it redirects to.
- **A rejected API key** (`401` or `403`) is not treated as an outage. Whatever `on_error` says (unset, `skip` or `fail`), the first rejection stops the whole check with exit code 3 and one message naming the node and its `base_url`, so a revoked key shows up in the exit code instead of as silent LLM-for-all spend. When the key went to that server, the message says `ARCHGUARD_SYSTEM_ONE_API_KEY` was rejected; when it didn't, it says the server needs a key and which origin the key is sent to.
- **`--dry-run` still asks.** The node runs before the judgments it screens, so file content is sent to the server, and hosted Jev bills it (about $0.0003 per call, so two calls per file under `--since`); only the LLM judgments are counted instead of sent.
- **When the server fails** (an error response, a refused connection, a timeout, or a file over the model's size limit), `on_error: skip`, the default after a `rank` node, prints a warning and passes every candidate on to the LLM, so the check costs more but misses nothing. `on_error: fail` fails the check (see below); a file over the size limit is `precondition_not_met`, any other failure `unavailable`. A rate-limited (`429`) or overloaded (`529`) response is retried with backoff before it counts as a failure, unless the server asks to wait longer than `timeout`.
- **Hosted Jev's size limits,** measured on 2026-11-05 with `jev-latest`, may change with the model: the file text (each side, for a diff) can be about 32k tokens, and the questions (every rule of every candidate ADR, with its examples) have a separate budget that took 200k characters but not 600k. 1280 questions in one call passed. Every question is sent in one call per side, so a large rule set isn't split across calls. Over a limit, the warning or failure is printed under the file's name and says the file or its rules (or, with `for_each: adr`, its candidate ADRs) are over the model's input limit, because the server's error doesn't say which. A skipped `ask` node isn't listed in the report or `--format json`; only the printed warning names the file.
- **Write rules the model can check literally.** A rule naming one concrete condition (`Code MUST NOT print to stdout`) screens well; one that names files or packages that later move, or bundles several conditions, scores poorly on compliant and violating code alike.

##### Choice and score questions

Besides `noul`, an `ask` node can ask a `choice` or a `score` question, for each rule or each ADR like any other. Each one sets `criteria` and keeps ADRs by its own `keep` keys.

```yaml
    - name: relation
      job: ask
      with: system-one
      type: choice # The model gives a probability for each option
      for_each: adr
      instructions: "How does this code relate to the following decision? {adr}"
      criteria:
        breaks: the code goes against the decision
        risks: the code may go against the decision
        follows: the code follows the decision
        unrelated: the decision doesn't apply to this code
      keep:
        options: [breaks, risks] # Their probabilities are added up
        threshold: 0.5
        top_k: 3

    - name: relevance
      job: ask
      with: system-one
      type: score # The model places the code on a scale of levels
      for_each: rule
      instructions: "How much does the following rule apply to this code? {rule}"
      criteria: # Lowest first
        - none: the rule doesn't apply to this code
        - loosely: the code touches what the rule is about
        - directly: the rule governs this code
      keep:
        min: loosely
```

| `type` | `criteria` | `keep` |
|---|---|---|
| `noul` | none | `threshold` (required), `top_k` |
| `choice` | a mapping of 2 to 255 option names to descriptions | `options` (required), `threshold` (required), `top_k` |
| `score` | a list of 2 to 10 levels, lowest first, each written `name: description` | `min` (required), `top_k` |

- **A `choice` ADR scores the probabilities of `keep.options` added up,** and is kept at or above `keep.threshold`. `keep.options` must name options in `criteria` and leave at least one out, since every option together always adds up to about 1.
- **A `score` ADR scores a number from 0 (the lowest level) to the top level's position,** for example 1.7 between `loosely` (1) and `directly` (2), because the model's answer is weighted across the levels. A score counts as its nearest level, so `min: loosely` keeps an ADR scoring 0.5 or more, and `min: directly` one scoring 1.5 or more. `keep.min` must name a level in `criteria` other than the lowest, which would keep every ADR. `score` stops at 10 levels, hosted Jev's limit, even though Kev takes more, so one pipeline runs on both.
- **Point the question the right way.** A `noul` question keeps the yes side, a `choice` keeps the options you list, and a `score` keeps the high end, so write the levels from "isn't worth judging" up to "is worth judging". Nothing checks the direction.
- **Option and level names and descriptions are sent as written.** Placeholders like `{rule}` or `{adr}` are only replaced in `instructions`, so a placeholder in `criteria` stops `archguard check` with exit code 3. So do a missing or empty `criteria`, a count outside the limits, a repeated name, and a `keep` key that doesn't belong to the node's `type`, such as `keep.threshold` on a `score` node.
- **The criteria count against the question budget.** Every question of a node is asked in one call, and each carries its type's whole `criteria`, so long descriptions on many rules add up (see the size limits above).
- **`--debug`** prints a `score` node's floor by its level, as `min loosely, from 0.50`.

#### A second LLM

A `judge` or `suggest` node can take its own `llm` block. A node without one uses the top-level `llm` block. What a node's block takes from `llm` depends on its provider, because `llm`'s model, `base_url`, token limit and prices fit only `llm`'s provider:

- **On `llm.provider`,** or with no `provider`, the block sets only the keys that differ, and takes every key it leaves out from `llm`.
- **On another provider,** the block starts fresh. It must set `model`, and a key it leaves out keeps its default: the provider's own host and temperature, a `max_tokens` of 8000, and no prices. A judge still takes `llm.system_prompt`.

```yaml
llm:
  provider: ollama
  model: <model>
  temperature: 0.0

analysis:
  pipeline:
    - name: shortlist
      job: rank
      with: cosine

    - name: judge
      job: judge
      with: llm
      llm:
        provider: claude
        model: <model>
        max_tokens: 150000

    - name: suggest
      job: suggest
      with: llm
```

Here the judge runs on Claude with Claude's default temperature, since a node on another provider inherits nothing but `system_prompt`, and the suggestions are written by the `llm` block's Ollama model at a temperature of `0.0`.

- **The keys** are those of the `llm` block, except that a `suggest` node can't set `system_prompt`: suggestions are written with ArchGuard's own prompt. An empty `provider`, another provider without a `model`, one price without the other, an unknown key, or an `llm` that isn't a mapping, stops `archguard check` at startup with exit code 3 and a message naming the node. A `rank` or `ask` node can't take one. `archguard index` doesn't read node `llm` blocks.
- **The `suggest` node** writes the suggestions under `--suggest-fixes` and does nothing without it, though its provider is still checked at startup. With no `suggest` node, the judge's LLM writes them. It comes right after the judge, and a pipeline has at most one.
- **The API key.** A node on the same provider as `llm.provider` uses `ARCHGUARD_API_KEY`. A node on another provider reads `ARCHGUARD_<PROVIDER>_API_KEY`, such as `ARCHGUARD_CLAUDE_API_KEY`, and never falls back to `ARCHGUARD_API_KEY`, so one provider's key is never sent to another. A missing key prints a warning, as it does for `llm`.
- **The judge's LLM sets the sizing.** Its `max_tokens` and tokenizer decide whether a file is judged whole, as a diff or truncated, and `--dry-run` counts with them. Its `system_prompt` is the judge's system prompt. An `ask` node reads what the judge reads, so a file over the System One model's own limit is a failure of that node, and the node's `on_error` decides what follows: under `skip`, the default after a `rank` node, it passes its candidates on with a warning; under `fail`, always the case for a first node, it fails the file.
- **A suggestion that is too big.** When the judged content is over the suggest step's `max_tokens`, the suggestion gets the file's diff if it has one that fits. Otherwise there is no suggestion for that violation, and a warning names the file.
- **Prices.** Judgments are priced with the judge's `cost_per_1k_input_tokens` and `cost_per_1k_output_tokens`, and suggestions with the suggest step's (see [Token Usage and Cost](#token-usage-and-cost)). A node's block sets both prices or neither. One that sets neither takes `llm`'s on `llm.provider` and has none on another provider.
- **Embeddings** still use `llm` and `vector_store`; a node's `llm` block never changes them.
- **The cache.** A judgment is cached under the judge's provider, model, `base_url` and `temperature`, and a suggestion under the suggest step's, its `max_tokens` and the file's diff, so changing any of them judges or suggests again.

#### When a node fails

By default, if a `rank` node fails for a file (for example the embedding call errors), ArchGuard skips that file, prints the error, lists it under the report's skipped files, and the run still exits `0`, unless no ADR check returned a verdict in the whole run, which exits `8`. Set `on_error: fail` on a node to fail the check instead:

```yaml
analysis:
  pipeline:
    - name: shortlist
      job: rank
      with: cosine
      on_error: fail

    - name: judge
      job: judge
      with: llm
```

Under `fail`, a failed node stops that file's remaining nodes, other files still run, and every failure is printed with its node, file and error. The run then exits non-zero:

| Failure kind | Meaning | Exit code |
|---|---|---|
| `unavailable` | A dependency did not respond, such as the embedding provider | `6` |
| `precondition_not_met` | The node could not run at all, such as no embedding provider being configured | `7` |

A run with both kinds exits `7`. `on_error: skip` behaves exactly like leaving it unset. An `ask` node under `skip` passes the file's candidates on instead of skipping the file, and a first `ask` node defaults to `fail` (see [Asking System One models](#asking-system-one-models)). The `judge` and `suggest` nodes take no `on_error`. With `--update-baseline`, a `fail` failure exits `6` or `7`, and a run left with no ADR check exits `8`, without writing the baseline. Under `--format json` the failures are listed in a `failures` array (see [Machine-Readable Output](#machine-readable-output)).

### ADR Format

ArchGuard parses ADRs from Markdown files. Strict **YAML frontmatter** is required.

**Location:** Store your ADRs in the folder specified by `analysis.adr_path` (default `./docs/arch`).

**ADR IDs:** By default, an ADR's ID is derived from its filename by splitting on the first hyphen (`0001-use-postgres.md` → `0001`). If your naming convention doesn't fit that pattern (e.g. `adr-1-use-postgres.md` and `adr-2-use-kafka.md`, which would otherwise both collapse to `adr`), set `analysis.adr_id_pattern` to a regex (for example `adr_id_pattern: '^adr-(\d+)-'`): capture group 1 is used if the pattern defines one, otherwise the whole match is used. A pattern with more than one capture group is a config error (exit `3`), because it is unclear which group is the ID; use `(?:...)` for groups that are not the ID. A file whose name doesn't match the pattern falls back to the default first-hyphen split, so mixed-convention corpora are handled gracefully. If the pattern matches none of the ADR files, `index` and `check` print a warning (on stderr for `check`), since every ID then comes from the fallback. Leave it unset for the default behavior.

**Frontmatter Field Mappings:** If your existing ADR corpus uses different frontmatter key names (e.g. MADR-style or your own house convention), set `analysis.frontmatter_mappings` to remap any of the five canonical fields (`title`, `status`, `scope`, `similarity_threshold`, `rules`) to the YAML key your files actually use:

```yaml
analysis:
  frontmatter_mappings:
    scope: "applies_to"
```

With this configured, an ADR's `applies_to: "**/*.go"` frontmatter key is read as `scope`. Any field left out of the mapping keeps reading its canonical key unchanged — this is a per-field override, not an all-or-nothing schema replacement. A mapping naming an unknown canonical field, or one that would make two fields read the same YAML key, is rejected at startup. Because `rules` reads the `rules` key by default, mapping another field onto `rules` is rejected too; the error tells you to remap `rules` itself (for example `rules: rules_field`).

```markdown
---
title: "No Secrets in Logs"
status: "Accepted"
scope: "**/*.go" # Glob pattern matching file paths to apply this ADR to
similarity_threshold: 0.65 # Optional: overrides vector_store.similarity_threshold for this ADR only
---

## Context

Logging sensitive data is a security risk.

## Decision

Do not print passwords or secrets to console logs.
```

`scope` can also be a YAML list of globs, matched with OR semantics (the ADR applies if *any* pattern matches):

```yaml
scope:
  - "internal/api/**"
  - "internal/handlers/**"
```

**Frontmatter Fields:**

- `title` (Required): Human friendly title.
- `status` (Required): Must match a value in `analysis.accepted_statuses`.
- `scope` (Optional): A glob pattern (e.g., `src/**/*.ts`) or a YAML list of glob patterns matched with OR semantics. Supports standard Go globbing and recursive `**` patterns.
- `similarity_threshold` (Optional): Float overriding the global `vector_store.similarity_threshold` for matching against this ADR only. Falls back to the global value when unset.
- `rules` (Optional): Screening rules stating what a violation of this ADR looks like. See [Screening Rules](#screening-rules).

#### Screening Rules

An ADR can state, as short rules, exactly what violating code looks like. ArchGuard loads and indexes these rules for violation-screening scorers, which an [`ask` node](#asking-system-one-models) uses to decide which ADRs reach the LLM; without one, rules don't change which ADRs `check` judges or what it reports. The usual place is a `## Rules` section in the body, where each bullet is one rule:

```markdown
## Rules

- All code MUST be written in Go.
- There MUST NOT be hand rolled logic where a well-tested library exists to solve the same problem
```

The section is found by its heading text (`Rules` by default, set `analysis.rules_heading` to use another), matched at any heading level, ignoring case, inline formatting and a trailing colon (so `## **Rules:**` matches), and it ends at the next heading of the same or a higher level. Only the top-level bullets are rules, with any task-list checkbox (`[ ]`, `[x]`) dropped; nested bullets and prose around the list are ignored, so a rule can carry its own explanation underneath.

Rules can also go in the frontmatter, as a list of statements. A rule written as a mapping can add examples of violating and compliant code:

```yaml
rules:
  - All code MUST be written in Go.
  - statement: Handlers must not import the database package directly
    violating:
      - 'import "app/db"'
    compliant:
      - call the repository interface instead
```

If an ADR declares rules in both places, only the frontmatter rules are used. An ADR with malformed rules (for example `rules: yes`, or a bullet in the rules section that has no text of its own) still loads and is still judged, just without its rules: `archguard index` and `archguard check` print a warning, and the `archguard index` summary lists it under `Rules ignored (malformed)` with the reason. Rules are stored in the index alongside each ADR, so editing only an ADR's frontmatter rules is picked up by the next `archguard index`, and with the local index by the next `archguard check` too.

### Embedded Sections

By default ArchGuard embeds each ADR's whole body, so narrative sections such as Context take part in deciding which ADRs a changed file is matched against. `analysis.included_headers` and `analysis.excluded_headers` choose which `##` sections are embedded instead:

```yaml
analysis:
  included_headers: # embed only these sections
    - Decision
    - Rules
  # excluded_headers: # or embed every section but these
  #   - Context
```

- A section runs from its `##` heading to the next `#` or `##` heading, so it includes any `###` beneath it. Headings are matched ignoring case, inline formatting and a trailing colon, like `rules_heading`.
- With `included_headers`, text before the first `##` heading is left out; with `excluded_headers` it is kept. Each ADR's title and status are always embedded.
- When both are set, `included_headers` applies and a warning says `excluded_headers` is ignored.
- Only the embedding changes: the LLM still judges each file against the full ADR.
- An ADR with no text left to embed is not indexed, and the `archguard index` summary lists it under `Failed to embed or persist`.
- Changing either setting embeds every ADR again on the next `archguard index`, and with the local index on the next `archguard check` too.

### Remote Vector Databases (pgvector)
By default, ArchGuard stores your ADR embeddings in a local `.archguard/index.json` file. For large teams or CI environments, you can centralize this index using PostgreSQL and the `pgvector` extension.

Simply provide a connection string in your `archguard.yaml` or set the `ARCHGUARD_DB_URL` environment variable:

```bash
export ARCHGUARD_DB_URL="postgresql://user:pass@host:5432/db"
archguard index
```

This will automatically create the `archguard_adrs` table and safely scope all ADRs by your repository's Project Name, preventing conflicts across different codebases sharing the same database. ArchGuard automatically manages an HNSW vector graph on this table and uses `ON CONFLICT DO UPDATE` queries to safely maintain the database state without locking table scans.

*Note:* If you're upgrading an existing PgStore install, run `archguard index` once after upgrading. A fix corrected how each ADR's ID and scope are stored in Postgres; existing rows only pick it up on their next index run, and until then `archguard-ignore` suppression, baseline scoping, and the `scope` glob filter may not work correctly for ADRs indexed before the upgrade.

---

## 📖 Usage Guide

### CLI Commands

- `archguard init`: Interactive setup for local development. Creates config, ADR directory, and scaffolding.
- `archguard index`: Parses ADRs and generates vector embeddings. **Run this whenever you add or edit an ADR.** 
  - `--color <auto|always|never>`: Same as `check`'s `--color`.
  - `--config <path>`: Same as `check`'s `--config`.
  - *Note:* ArchGuard uses **Delta Indexing**: only new or edited ADRs are embedded, and the rest keep their saved embeddings unless `vector_store.model` or `vector_store.embedding_dim` changed, or a new ArchGuard version changed how embeddings are built. In that last case the next `archguard index` embeds every ADR again; with a local index, `archguard check` does it too. Feel free to run it frequently!
- `archguard check`: Scans your codebase for violations.
  - `(no arguments)`: Scans uncommitted changes (worktree).
  - `<path>`: Scans a specific file or directory.
  - `--staged`: Scan only staged (index) changes.
  - `--all`: Scan all tracked files.
  - `--since <ref>`: Scan the files that differ between `<ref>` and `HEAD`, judging only the lines the change added or removed; a finding that quotes only code the change left alone is dropped (see [ADR 0030](docs/arch/0030-judge-the-change-under-since.md)). For a pull request, use its base commit; if `<ref>` has moved on since the branch started, use `$(git merge-base <ref> HEAD)`. Cannot be combined with paths, `--staged`, `--all` or `--update-baseline`.
  - `--whole-file`: With `--since`, judge each changed file in full instead of only the lines the change touched, so touching a file means leaving it compliant: a violation on a line the change did not touch is reported too. Needs `--since`.
  - `--debug`: Enable verbose logging.
  - `--debug-rejected`: With `--debug`, list every ADR a node rejected on its own line, with its score, instead of one summary line per reason. Needs `--debug`.
  - `--ci`: Enable CI-safe mode. It needs a scope (`--since`, `--all`, `--staged` or paths): a CI checkout has no uncommitted changes, so a bare `--ci` would check nothing and is rejected.
  - `--update-baseline`: Scan the full repository (regardless of other flags/args) and overwrite `archguard-baseline.json` with every currently-detected violation. The run ends with a report of what it recorded (see [Reading a Check Run](#reading-a-check-run)).
  - `--baseline-reason <text>`: With `--update-baseline`, records `<text>` (e.g. `"accepted-debt"` or `"false-positive"`) as the reason on every entry collected this run, applying to all entries rather than just newly baselined ones. Has no effect without `--update-baseline`.
  - `--format <text|json>`: Output format, default `text`. With `--format json`, stdout carries a single JSON document and nothing else (no banner, no progress/debug text — that goes to stderr instead), so it's safe to pipe into another tool. Exit codes are unchanged. Has no effect with `--update-baseline`, which always prints its baseline report as text.
  - `--output <path>`: Write the report (text or JSON, per `--format`) to `<path>` instead of stdout. The file has no color, stdout stays empty, and the log says where the report was written. A relative path is taken from the directory you ran the command in. The directory must already exist; a missing directory, a path that is itself a directory, or the baseline file (`archguard-baseline.json`) exits `1` before any analysis runs. Also works with `--update-baseline`.
  - `--config <path>`: Read the config from `<path>` instead of `archguard.yaml` at the repository root, for example a CI-only config. A relative path is taken from the directory you ran the command in. A missing or unreadable file exits `3` and names the path.
  - `--color <auto|always|never>`: When to color output, default `auto`. `auto` colors only a stream that is a terminal, and turns color off when `NO_COLOR` is set to a non-empty value, `TERM=dumb`, or `CI` is set (so CI logs stay plain; pass `--color=always` to color them). `always` and `never` override all of that. `--format json`'s stdout is never colored.
  - `--suggest-fixes`: For each newly-reported violation, make a second LLM call for a short, unverified remediation pointer (never a guaranteed fix). Off by default — this roughly doubles LLM calls for files with violations.
  - `--dry-run`: Preview what a check would cost. Everything up to the judgment calls runs, embeddings included, then each judgment is counted instead of sent (see [Token Usage and Cost](#token-usage-and-cost)). Reports no violations and exits `0` unless an error stops the run (a config, index, git or report-write error). Cannot be combined with `--update-baseline`.

### Automation & Exit Codes

- **0**: Success (no new violations found; baselined violations and unverified findings still exit 0). A `--dry-run` exits 0 unless an error stops it.
- **1**: General error (e.g. not run inside a git repository, baseline file I/O failure), or the command's primary output (results, help, the JSON document) could not be written, e.g. a closed stdout. This takes precedence over every other code except an interrupt.
- **2**: Usage error (missing/unknown command, bad flags).
- **3**: Config error (failed to load or validate `archguard.yaml`).
- **4**: Architectural drift detected. The report is the result, so no `Error:` line repeats it.
- **5**: Index error (failed to build, load, or fetch ADRs for the vector store), or the index holds no ADRs for the project. `check` never builds a Postgres index itself, so a new or emptied one fails until you run `archguard index`. See [ADR 0046](docs/arch/0046-an-empty-index-fails-check.md).
- **6**: A node with `on_error: fail` could not reach a dependency it needs, such as the embedding provider (see [When a node fails](#when-a-node-fails)).
- **7**: A node with `on_error: fail` could not run because a precondition was not met, such as no embedding provider being configured. If a run has both kinds of failure, it exits `7`.
- **8**: Errors left the run with no ADR check: files were skipped or ADR checks failed (for example the database, the embedding provider or the LLM was unreachable) and no ADR check returned a verdict. The report still lists what failed. A run where at least one ADR check returned a verdict exits as usual, with the failures listed in the report. A file skipped as too large under `--ci` does not count. See [ADR 0032](docs/arch/0032-a-run-that-checked-nothing-fails.md).
- **130**: Interrupted by SIGINT or SIGTERM (Ctrl-C, or a cancelled or timed-out CI job). In-flight git and LLM calls are cancelled, no report is printed, and `--update-baseline` leaves the existing baseline file untouched. A second signal kills the process immediately; CI runners typically send SIGINT, then SIGTERM a few seconds later, which is that second signal.

Codes `6` and `7` take precedence over `4`: a run that also found drift still exits `6` or `7`, because the check was incomplete. They are only returned when a node sets `on_error: fail`; by default a failed `rank` node skips its file, and the run exits `0` unless that left it with no ADR check (`8`) (see [When a node fails](#when-a-node-fails)). Codes `6` and `7` also take precedence over `8`.

### Reading a Check Run

In text mode a `check` run produces two outputs. **stdout carries the report**, printed once at the end of the run. **stderr carries the log**: the banner, progress, warnings, and one line per finding as it happens. That lets you keep the report without the noise:

```bash
archguard check --all > report.txt
```

The report lists every new violation grouped by file, then any unverified findings, then everything the run could not check in full, then a line saying how much was checked, then one summary line, then the tokens the run consumed (see [Token Usage and Cost](#token-usage-and-cost)). This is a run with one violation and one ADR check that failed:

```
Violations:
src/auth.js
  [VIOLATION] 0007 No Secrets in Logs [Line 2]
    Reasoning: The login handler writes the user's password to the console.
    Code: console.log("password: " + user.password);

Failed ADR checks:
  src/flaky.js: ADR 0007 No Secrets in Logs: analysis failed after 3 retries: request timed out

Checked 2 file(s) against 3 ADR check(s); 4 file(s) had no relevant ADR.
1 new violation(s) in 1 file(s), 0 baselined. Not fully checked: 1 ADR check(s) failed.
Tokens: judgment 9840 input, 310 output; embeddings 620.
```

Each violation shows the ADR ID and title, the line, the reasoning, the quoted code, and the suggestion under `--suggest-fixes`. When the model wraps its quote in markdown (a fenced code block or inline backticks), the quote is matched, shown and baselined without the markdown, unless the backticks are part of the code itself. A run with nothing to report prints the coverage line, the result and the token line.

A finding is **unverified** when the code it quotes is not in what the model read: for a whole file, the file; for a large file analyzed through its diff, an added or unchanged line; under `--since`, an added or removed line. This happens when the model paraphrases, quotes the ADR instead of the code, or invents code. Unverified findings are listed under `Unverified findings` with their reasoning and quote, and counted in the summary, but they are not violations: a run whose only findings are unverified exits `0`. See [ADR 0031](docs/arch/0031-unverified-findings-and-the-exit-code.md).

```
Unverified findings (the quoted code was not found in what the model read, so they do not fail the run):
src/auth.js
  [UNVERIFIED] 0007 No Secrets in Logs
    Reasoning: The handler logs the session token.
    Code: logger.info(session.token)
```

Anything the run could not check in full is listed with its reason, and counted by kind in the summary:

- **Skipped files**: nothing in the file was checked. This includes a file too large to analyze in `--ci` mode.
- **Partly checked files**: the file was too large for the LLM, so only a truncated view of it was checked. In `--ci` mode such a file is skipped instead.
- **Failed ADR checks**: the file was checked against its other ADRs, but this ADR's verdict is missing, usually because the LLM request failed.
- **Failed nodes**: a node with `on_error: fail` failed (see [When a node fails](#when-a-node-fails)).

The coverage line tells a clean run from one that checked nothing. A file is **judged** when at least one ADR check returned a verdict for it, and **ADR checks** counts those verdicts, cached ones included. A file has **no relevant ADR** when it was read in full and no ADR was left for it: none matched its `scope`, or every match scored below the threshold. When some of those files had candidates that all scored below the threshold, the line says how many, for example `5 file(s) had no relevant ADR, 4 of them because every candidate scored below the threshold.` That usually means the threshold is too high for your embedding model (see [Choosing `similarity_threshold`](#choosing-similarity_threshold)). Files whose candidates an [`ask` node](#asking-system-one-models) dropped are counted apart, as `1 because the breaks-a-rule node dropped every candidate`, since that is not an embedding threshold problem. Skipped and partly checked files are in the lists above and are not counted as judged; a partly checked file's verdicts still count as ADR checks, so a run can show more ADR checks than judged files. When no file was judged, a run with no violations says `No new architectural violations found, but no file was checked against an ADR.`, and adds that every candidate scored below the threshold, or which node dropped every candidate, when that is why. The exit code is the same either way, unless errors left the run with no ADR check, which exits `8`.

The log on stderr names each violation on one line, with or without `--debug`:

```
src/auth.js
  src/auth.js: violates ADR 0007 (No Secrets in Logs), line 2
```

With `--debug`, each node logs how many candidate ADRs it received and kept, each kept ADR with its score, and one line per reason for the ones it rejected: their count, their score range, and the threshold or the `top_k` limit. Each ADR check then logs its outcome on one line, with the ADR's score from the last node that scored it: `compliant`, `violation`, `failed`, or `cached` added to either of the first two. Without `--debug`, a file with no finding that was not skipped logs nothing.

```
src/auth.js
  [DEBUG] Context mode: full
  [DEBUG] Node shortlist: 20 candidate(s) received, 3 kept
  [DEBUG] Kept: No Secrets in Logs (score 0.82)
  [DEBUG] Kept: Structured Logging (score 0.79)
  [DEBUG] Kept: Error Wrapping (score 0.74)
  [DEBUG] Below threshold: 12 ADR(s), scores 0.31 to 0.59 (threshold 0.60)
  [DEBUG] Cut by top-K limit: 5 ADR(s), scores 0.61 to 0.72 (limit 3)
  [DEBUG] ADR 0007 (No Secrets in Logs), score 0.82: compliant
  [DEBUG] ADR 0012 (Structured Logging), score 0.79: compliant (cached)
  [DEBUG] ADR 0003 (Error Wrapping), score 0.74: compliant
```

When ADRs set their own `similarity_threshold`, the below-threshold line gives the range of thresholds that applied. Add `--debug-rejected` to list every rejected ADR on its own line instead, with its score and its threshold or its rank among the ADRs that cleared the threshold.

`archguard check --update-baseline` ends with a report in the same way: every recorded entry (file, ADR, line, reason), every violation it could not record and why (the quoted code is not in the file, so it could suppress nothing), and the files not fully checked, then the path written and the totals:

```
Recorded:
  src/auth.js: ADR 0007 No Secrets in Logs, line 2 (reason: accepted-debt)

Baseline written to archguard-baseline.json: 1 recorded, 0 not recorded.
```

### Token Usage and Cost

The report ends with the tokens the run consumed, as each provider reported them:

```
Tokens: judgment 48210 input, 1630 output (estimated cost 0.169080); embeddings 1240 (estimated cost 0.000025).
```

- **judgment** is the chat calls that judged a file against an ADR, retries included. A cached verdict makes no call and adds nothing.
- **suggestions** appears with `--suggest-fixes` and counts the remediation calls separately. A cached suggestion adds nothing.
- **asking** appears when the pipeline has an `ask` node and counts the tokens the System One server reported, under `--dry-run` too, since the node still asks. System One models have no price setting, so it has no estimated cost.
- **embeddings** counts the embedding calls: one per file scored, plus any index rebuild the run triggered. `vector_store.provider` can differ from `llm.provider`, so it is reported on its own.

Calls that only count tokens to fit a large file into `llm.max_tokens` are not included. A figure is `unavailable`, never `0`, when the provider did not report it: Gemini's and Ollama's embedding endpoints never do, and an OpenAI-compatible server may leave it out. One unreported call makes its whole figure unavailable.

To turn tokens into a cost, set the price per 1,000 tokens in `archguard.yaml`: `llm.cost_per_1k_input_tokens` and `llm.cost_per_1k_output_tokens` (both or neither), and `vector_store.cost_per_1k_tokens`. A judge or `suggest` node with its own `llm` block is priced with that block's pair (see [A second LLM](#a-second-llm)). ArchGuard has no built-in prices, and the cost is in whatever currency your prices are. **It is an estimate, not your bill:** it is the reported tokens times your prices, and it does not account for discounts, cached-input or batch pricing, failed calls the provider still billed, or price changes. See [ADR 0034](docs/arch/0034-token-usage-is-what-the-provider-reported.md).

`--dry-run` previews a run's cost without paying for the judgments. It embeds and scores files as usual, so its embedding figure is real, then counts the prompt each judgment would send with the chat provider's tokenizer instead of sending it. A judgment a cached verdict would answer costs nothing and is counted apart. The output tokens depend on the answer, so they are not projected and the estimated cost covers the input alone. The report lists what would be called instead of findings:

```
Dry run: 12 ADR check(s) would call the model and 3 would be answered from the cache; nothing was judged.
Tokens: judgment 48210 input, output not projected (estimated cost 0.144630); embeddings 1240 (estimated cost 0.000025).
```

With `--suggest-fixes` too, the cost of suggestions is not projected, since a dry run finds no violations to suggest a fix for, and the log says so in one line.

### Machine-Readable Output

`archguard check --format json` prints a single JSON document to stdout (all progress/debug/error text moves to stderr) so it can be piped into another tool:

```json
{
  "violations": [
    {
      "file": "internal/api/handler.go",
      "adr_id": "0003",
      "adr_title": "Repository Pattern for Data Access",
      "line": 42,
      "reasoning": "Handler queries the database directly instead of going through a repository.",
      "quoted_code": "db.Query(\"SELECT * FROM users WHERE id = ?\", id)",
      "suggestion": "Move the query into a repository method and call that from the handler instead."
    }
  ],
  "count": 1,
  "unverified": [],
  "coverage": { "files_judged": 2, "adr_checks": 3, "files_without_relevant_adr": 4, "files_below_threshold": 3, "files_screened_out": 1 },
  "nodes": [
    { "name": "shortlist", "received": 6, "kept": 4, "duration_ms": 812 },
    { "name": "breaks-a-rule", "received": 4, "kept": 2, "duration_ms": 640 }
  ],
  "usage": {
    "judgment": { "input_tokens": 48210, "output_tokens": 1630, "estimated_cost": 0.16908, "calls": 10, "cache_hits": 3, "cache_misses": 9, "retries": 1 },
    "suggestion": { "input_tokens": 3120, "output_tokens": 210, "estimated_cost": 0.01251, "calls": 1, "cache_hits": 0, "cache_misses": 1, "retries": 0 },
    "embedding": { "tokens": null, "estimated_cost": null, "calls": 6 },
    "files": [
      { "file": "internal/api/handler.go", "duration_ms": 4210 },
      { "file": "internal/api/routes.go", "duration_ms": 1980 }
    ]
  }
}
```

`coverage` holds the same counts as the text report's coverage line. `files_judged: 0` means no file reached the model, which is not the same as a clean run; `files_without_relevant_adr` shows how many files had no ADR to be checked against, `files_below_threshold` how many of those had candidate ADRs that all scored below the threshold, and `files_screened_out` how many had candidates that an `ask` node dropped.

`nodes` lists every node that chooses candidates, in pipeline order; the `judge` node's work is in `usage` instead. For each node, `received` and `kept` are the candidate ADRs it was handed and passed on, and `duration_ms` is the total time spent applying the node (scoring, thresholding and, under `--debug`, writing its debug output), each summed across every file that reaches scoring (a file skipped earlier, such as a truncated file in `--ci` mode, adds nothing). Because files are checked concurrently, `duration_ms` can exceed the run's wall-clock time. A node that received no candidates reports zeros. Use it to see how much each node narrows the candidates and what that costs. `archguard check --debug` shows the same per file: the candidates each node received, the ones it kept with their scores, and a summary of the ones it dropped (see [Reading a Check Run](#reading-a-check-run)).

When a node with `on_error: fail` fails, the document also carries a `failures` array, each entry with the `node`, the `file`, the `kind` (`unavailable` or `precondition_not_met`) and the underlying `error`; the array is omitted when nothing failed. The error text itself goes to stderr. The document has no field for skipped files or failed ADR checks, so a run that had any prints a one-line warning to stderr.

`usage` holds the same figures as the text report's token line (see [Token Usage and Cost](#token-usage-and-cost)). `suggestion` is present only with `--suggest-fixes`, and never under `--dry-run`. `asking` is present only when the pipeline has an `ask` node, and its `estimated_cost` is always `null`. Under `--dry-run`, `judgment.output_tokens` is `null`, `judgment.estimated_cost` prices the input alone, and the document also carries `"dry_run": { "judgment_calls": 12, "cached": 3 }`. A count the provider did not report is `null`, and so is `estimated_cost` when no price is set or there is no count to price.

`usage` also says where the calls and time went, which the text report does not show:

- `calls` is every request sent to the provider, failed ones and retries included.
- `cache_hits` counts the ADR checks (or suggestions) answered from the cache, which make no call. `cache_misses` counts the ones that went to the model, once each however many retries they took, so `calls` is `cache_misses` plus `retries`. Under `--dry-run` a miss is a judgment the run would have sent, and `calls` is `0`.
- `embedding.calls` counts query embeddings and any index rebuild's, failed ones included.
- `files` lists every file the run checked, slowest first, with the time it took in `duration_ms`: reading it, scoring its candidates and every ADR check on it, waits between retries included. Files are checked concurrently, so the durations can add up to more than the run's wall-clock time.

`count` matches the number of new (non-baselined) violations that drives the `4` (drift detected) exit code above. `unverified` lists the unverified findings with the same fields, a `line` of `0`, and no `suggestion`; they are not counted in `count`. `suggestion` is present only when `--suggest-fixes` was passed; it's an LLM-generated pointer, not a verified or guaranteed fix, and it is omitted from the JSON entirely (not an empty string) when `--suggest-fixes` is off or the LLM produced nothing.

### Suppression

Intentionally ignore a violation for a specific file using a comment:

```go
// archguard-ignore: 0001
```

- The ignore token must match the **ADR ID** — by default the numeric prefix of the filename, or whatever `analysis.adr_id_pattern` extracts if configured.
- The comment must be in the file's first 2000 bytes. One further down is not seen.

### Continuous Integration (CI)

You can run ArchGuard in your CI pipeline to prevent architectural drift from being merged into your main branch.

#### GitHub Actions

ArchGuard is available on the GitHub Marketplace. You can use our official composite action in your `.github/workflows/` files:

```yaml
name: ArchGuard Check
on: [push, pull_request]

jobs:
  archguard:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - name: Run ArchGuard
        uses: Tgenz1213/ArchGuard@main
        with:
          provider: 'ollama'
```

This action automatically sets up Go, installs ArchGuard, and runs `archguard check --ci` on the files your pull request or push changed. If you set `provider: 'ollama'`, it will also automatically install and configure Ollama with the required models.

| Input | Default | Meaning |
|---|---|---|
| `provider` | required | The provider configured in `archguard.yaml`. |
| `scope` | `changed` | `changed` checks the files the event changed; `all` checks every tracked file. |
| `base` | the pull request base, or the commit before a push | The commit to compare against when `scope` is `changed`. |
| `debug` | `false` | `true` passes `--debug`, which logs each file and ADR the check judged. |
| `config` | `archguard.yaml` | A config file to read instead, relative to the repository root, for example a CI-only config. Passed as `--config`. |

The action fetches the base commit itself, so `actions/checkout` needs no `fetch-depth` change. When an event has no base (for example `workflow_dispatch` or the first push of a branch), the action checks every tracked file. Use it on `pull_request` events: under `pull_request_target` the default checkout is the base branch, so there is nothing to compare unless you check out the pull request's head yourself.

Inside GitHub Actions, each new (not baselined) violation is also printed as an error annotation, so it shows on the pull request next to the file and line that caused it, titled with the ADR's ID and title. Each unverified finding is printed as a warning annotation on its file. When the line isn't known, the annotation is on the file. GitHub shows at most 10 error annotations per step and 50 per job, so the report on stdout remains the full list. Annotations are not printed under `--format json`.

#### Other CI Providers

If you are not using GitHub Actions, run ArchGuard in your pipeline with the `--ci` flag. `--ci` needs a scope: use `--since <base commit>` to check what a change touched, or `--all` to check every tracked file.

**Warn-Open Policy:**
Large files may be truncated to fit the LLM context. In `--ci` mode, truncated files result in a **Warning** rather than a failure, ensuring your pipeline doesn't break due to inconclusive analysis on massive files.

---

## 🔬 Technical Details

- **Semantic Search**: Uses cosine similarity to find relevant ADRs based on the code being analyzed.
- **Index Optimizations**: Employs Delta Indexing to bypass redundant LLM API calls on unchanged files, concurrent provider routines to mask network latency, and conditional HNSW graph maintenance routines in Postgres.
- **Diff Analysis**: A file over the token limit that has uncommitted changes is analyzed through its diff. A violation's line is still its line in the file: the quoted code must be in an added or unchanged line of the diff, preferring an added one, and a quote that is only in a removed line is reported as not found.
- **Smart Truncation**: Files exceeding the token limit are rolled back to the nearest newline character to preserve code integrity during analysis.
- **Caching**: Analysis results are persisted in `.archguard/cache` based on a hash of the model, ADR content, and file content to reduce API costs and execution time. An entry that cannot be read prints a warning and is judged again.
- **Baseline Mode**: Run `archguard check --update-baseline` to snapshot every currently-detected violation into `archguard-baseline.json` at the repository root. Subsequent `archguard check` runs load it automatically (no extra flag needed) and treat a matching violation as already-known — excluded from the new-violation count and exit code, but still reported separately (e.g. "3 new violations, 12 baselined"). An entry is invalidated, and its violation re-surfaces as new, once the specific code it originally cited is no longer present in the file. Unlike `.archguard/index.json` and `.archguard/cache/`, `archguard-baseline.json` **is** committed to git, so a team's grandfathered violations travel with the repository. Suppression is per `(ADR, file)` pair, so a second, different violation of an already-baselined ADR in the same file stays hidden until the originally-cited code changes — periodically re-running `--update-baseline` is recommended to catch these.
- **Parallel Execution**: Coordinates analysis across files using a worker pool (defaulting to 5 concurrent workers).

## 🤝 Contributing

Contributions are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) for architectural overviews and technical standards.

## 📄 License

Distributed under the MIT License. See `LICENSE` for more information.
