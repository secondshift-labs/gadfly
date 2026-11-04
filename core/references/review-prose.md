# Review prose

These rules govern the review prose that a person reads: a finding's title, body and impact, a loupe summary, a thread reply, and the chat report a review skill prints. They apply the structural rules of ASD-STE100 Simplified Technical English. Verifier verdict lines are read by a skill, not a person, and are out of scope.

## Structure

- Use the active voice. Name the actor.
- Write one idea per sentence.
- MUST NOT use a semicolon. Split the sentence instead.
- MUST NOT use a phrasal verb ("spin up", "kick off", "reach out"). Use the single verb.
- MUST NOT freeze an action into a noun. Write "the handler retries", not "the handler performs a retry".
- Keep a noun cluster to three words or fewer.
- Keep every hedge. "May", "likely" and "not verified" are content, not noise.

## Length

These caps are hard. Hold every finding to these caps, whether or not a hook checks them. No gate reads a chat report, so a skill MUST hold its report to the same caps without one.

- A descriptive sentence MUST NOT exceed **25 words**. An instruction SHOULD NOT exceed **20 words**.
- A title MUST NOT exceed **12 words**.
- A body MUST NOT exceed **3 sentences**, and impact MUST NOT exceed **2 sentences**.
- A summary MUST NOT exceed **5 sentences**.
- A reply MUST NOT exceed **3 sentences**.

Each list item is its own sentence. A table row counts toward the word cap but not toward a field's sentence cap. Evidence that does not fit the caps goes into a code fence or `suggestedFix`.

## Briefs and Coverage

- Quoted material in a reviewer brief MUST keep its line breaks. Read tools truncate long lines, so a quote collapsed onto one line loses its tail with no sign.
- Execution unavailable MUST NOT count as incomplete coverage. Name the check that could not run and the command that would settle it. The review of the code it covers is still complete.

## Exempt

Code spans, fenced blocks, `suggestedFix`, URLs and file paths are exempt from every rule here. Put a literal identifier or value in backticks, and do not respell it.

## An explicit pass

For a rewrite pass over a finished draft, use a plain-language rewrite skill, if one is registered. Output MUST NOT claim STE compliance. These rules apply the structure of STE and do not check its approved dictionary.
