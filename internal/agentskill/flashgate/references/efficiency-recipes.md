# Efficiency recipes

## Answer a small question about a file

Pick the root and decide whether metadata alone answers the question. If content is needed, request the supported range, fields or small byte bound. Explain any truncation that limits the answer. Preserve a reusable identity only when the result supports it.

## Compare several independent items

Reuse the current authorized view. Prefer an admitted batch with per-item results when the operation supports it. Otherwise issue bounded individual calls. Preserve each success, denial and incomplete result so that one item cannot mask another.

## Confirm that content changed

Use an admitted current identity or conditional read for the same object. If no such mechanism is advertised, select the smallest authorized observation sufficient to establish change. A weaker observation can narrow the work but may leave byte equality undecided.

## Retrieve a large result

Bind the effective revision, result shape and session. Use a returned resource or continuation handle when supported and authorized for this result. Select bounded inline delivery when the current contract provides a suitable fallback. Keep a remaining or expired portion visible in the outcome, and avoid reissuing a mutation to recover its output.
