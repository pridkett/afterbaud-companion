# Solar Realms Elite

Each native `sre` installation has one signed galaxy. Use the exact galaxy
and empire names shown in the Galaxy Menu. The companion checks the
destination before visiting and the caller's empire before entering play.
A busy world or an older worker without guarded entry stops the job.

```sh
companion play -game sre -galaxy Renegade -character Testonia -deterministic
```

This visits the dashboard without entering a turn. Normal game maintenance
can run on a visit. To authorize one food planet for up to 2,000 credits,
leave the game at Government Spending (phase 11), then run

```sh
companion play -game sre -galaxy Renegade -character Testonia \
  -food-planet-credits 2000 -turns 1 -duration 1m -deterministic
```

The job only enters an already saved phase 11 with zero net colonization.
It checks the displayed price, credits, holdings, type and quantity, then
checks the debit and planet count before closing at Government Spending.
It never ends the turn, registers, attacks or handles diplomacy. Unexpected
prompts and renamed choices stop the job. With model planning enabled the
planner can also choose to keep the credits.

Each visit gets a separate checkout. Use `-file` for delivery. If a save
fails, inspect the game and journal before authorizing another visit.
A fresh visit reads the actual phase and net planet count. Purchases less
releases are tracked by SRE, so a manual release can restore eligibility.
Use the same galaxy for private records, for example

```sh
companion journal -game sre -galaxy Renegade -character Testonia
companion notebook export -game sre -galaxy Renegade -character Testonia -out notes.md
```

With a linked helper, press `!` on the full-screen Galaxy Menu or
Government Spending screen to ask a private question. `?` redraws the menu.
Closing the answer returns to the same decision without spending a turn.
