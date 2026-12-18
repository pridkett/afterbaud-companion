# One economic year in Barren Realms Elite

Use the native `bre-native` installation and an existing realm with
Player read and write access. Register in the terminal first. The DOS
`bre` installation is separate. The native worker must support a fresh
existing-only console and report the realm name, years played and turn
step. Use the exact realm name, which can differ from your board alias.

```sh
companion play -profile home -game bre-native -character Example \
  -turns 1 -buy-region -deterministic
```

This plays **one real year**, even if the turn limit is higher. The
companion opens today's news and checks the realm and balances again
before production. It declines the lottery, diplomacy and production
changes. It accepts full upkeep and feeding only when the requested
amount fits. It skips bank visits, covert operations, trading, attacks
and messages. Automatic payments and deposits follow your existing
game preferences. Events and normal upkeep may cost resources.

## Optional spending

Without `-buy-region` the companion skips purchases. With it, the
deterministic route buys one agricultural region if its displayed
price is at most 5,000 gold and at least 1,000 gold would remain.
This reserve applies to the optional purchase at spending. A later
automatic deposit can move the balance to the bank. The companion
checks both the new region count and the exact charge.

For a [configured planning route](MODELS.md), replace `-deterministic`
with `-models models.json -calls 1 -call-micros 0` for a free endpoint.
Use a sufficient cost bound and total budget for paid inference.
Only an affordable, authorized purchase needs a decision. The model
chooses between buying one region and saving the gold. It sees the
installation, goal, options and numeric balances, counts, price and
reserve. News, character names and transcripts stay out of the request.

## Interruption and private questions

A busy world defers play. Leave the lock in place and try again later.
An unfamiliar prompt, insufficient upkeep, lost authority or player
takeover stops the job. Inspect the [journal](JOURNAL.md) and realm
first. An unresolved journal entry blocks new play. Only the identical
console step can be replayed immediately after a lost reply.

A new job refuses an unfinished year. For saved spending at step 10,
use a fresh seat with `-resume`. This checks the current resources,
skips all purchases and finishes the year. Other partial phases need
manual review.

```sh
companion play -profile home -game bre-native -character Example \
  -resume -turns 1 -deterministic
```

[Private notes](NOTEBOOK.md) record balances and the result. The
[checkout](REPORT.md) omits strategy and purchases. Use `-file` to
submit after confirmed closure. Retry delivery separately from play.

With a helper available, press `!` at the ANSI realm menu to ask a
private question. The helper receives the submitted question without
a copy of the realm sheet. Escape cancels a draft. Dismissing the
answer returns to the same menu without consuming a turn.

## Local verification

Run `./scripts/check.sh` and then run the following with AgentTerm on
PATH and compatible local Afterbaud and BRE checkouts.

```sh
AFTERBAUD_DIR=/path/to/Renegade BRE_SOURCE_DIR=/path/to/bre ./scripts/pairing.sh bre
```

The disposable world exercises an ANSI question, held world lock,
lost reply, terminal takeover, one committed purchase, explicit resume
and verified checkout. It uses a local model fixture and no live account.
