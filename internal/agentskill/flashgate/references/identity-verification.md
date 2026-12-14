# Identity and verification

Reuse a previously observed identity only with the same root, operand and applicable authorization context. Identify which claim the task requires, such as a prior observation, a fresh observation, or a strong proof of current content. A timestamp or metadata observation by itself cannot establish exact byte equality.

Before rereading a payload, prefer an available verification or conditional read that proves the required claim for the selected operand. Interpret a not-modified result only under the exact negotiated contract. If verification or conditional retrieval is absent, use an admitted, bounded read where the task requires the bytes.

After an authorized mutation, bind a receipt to the intended operands and actual completion. If a timeout or interrupted response leaves the effect unknown, look for an admitted, independent observation of the post-state. Keep the outcome uncertain when the available observations cannot resolve it. A retry is a new write decision and requires the applicable preconditions.
