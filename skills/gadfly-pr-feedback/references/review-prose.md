# Review prose

These rules govern the review prose that a person reads: a thread reply, an answer comment, and the chat report a review skill prints. They apply the structural rules of ASD-STE100 Simplified Technical English. Verifier verdict lines are read by a skill, not a person, and are out of scope.

## Structure

- Use the active voice. Name the actor.
- Write one idea per sentence.
- MUST NOT use a semicolon. Split the sentence instead.
- MUST NOT use a phrasal verb ("spin up", "kick off", "reach out"). Use the single verb.
- MUST NOT freeze an action into a noun. Write "the handler retries", not "the handler performs a retry".
- Keep a noun cluster to three words or fewer.
- Keep every hedge. "May", "likely" and "not verified" are content, not noise.

## Length

These caps are hard. No gate reads a reply or a chat report, so a skill MUST hold its prose to these caps itself.

- A descriptive sentence MUST NOT exceed **25 words**. An instruction SHOULD NOT exceed **20 words**.
- A reply MUST NOT exceed **3 sentences**.

Each list item is its own sentence. Evidence that does not fit the caps goes into a code fence.

## Exempt

Code spans, fenced blocks, URLs and file paths are exempt from every rule here. Put a literal identifier or value in backticks, and do not respell it.

## An explicit pass

For a rewrite pass over a finished draft, use a plain-language rewrite skill, if one is registered. Without one, hold the draft to the rules above yourself. Output MUST NOT claim STE compliance. These rules apply the structure of STE and do not check its approved dictionary.
