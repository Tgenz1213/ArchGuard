/*
Package node narrows a file's candidate ADRs before the model is asked about
them.

A Scorer gives each candidate a score, and a Node keeps the candidates that
clear its threshold, best first, up to its limit. Each rank and ask node in
the pipeline is one Node with that node's name; they run in pipeline order,
and each sees only what the one before it kept.

It never finds violations; package analysis asks the model about the
candidates that survive, and a screening node only decides which of them it
asks about. Package config parses the pipeline settings, and package inference
talks to the System One server.

Terms:

  - Rank node: run by cosine. It scores each candidate by how similar its
    embedding is to the file's.
  - Ask node: run by a System One model, such as Jev or Kev. Asking per rule, it screens candidates by asking a
    question about each of their rules and scores an ADR by its
    likeliest-broken rule. Asking per ADR, it asks one question about each
    candidate, with the candidate's text in the question, and scores the ADR
    by the answer.
  - Value: the one number an answer scores: the probability of yes, the kept
    options' probabilities added up for a choice, or the score itself. Each
    side's answer becomes a value before the sides are compared.
  - Sides: what a scorer that answers without a quote reads, the whole file or
    each side of a diff, so a rule broken by removing code is still seen.
  - Pass-through: a candidate a scorer does not judge, such as an ADR with no
    rules in a node that asks per rule. The node keeps it whatever its threshold or limit.
  - Skipped: a node that failed under on_error: skip and passed its
    candidates on unchanged, rather than the file being skipped.
  - Unavailable: a node failed while running, such as a provider error.
  - Precondition not met: a node is missing something it needs to run, such
    as an embedder.
*/
package node
