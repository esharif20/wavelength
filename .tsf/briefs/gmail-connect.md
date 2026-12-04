# Gmail connect: one clear flow (owner, 2026-12-04)

The owner found Profile → Connections → Gmail accounts hard to follow while setting up the first account. They apply from two Gmail addresses, so adding a second has to be easy. Make it one coherent redesign of this panel, not more patches.

## What went wrong live (in order)
1. After "Add a Gmail account", the script link sat only in the closed add form. A hot-fix added "open the script" to the row (fa18e6a).
2. The owner could not find "Make a copy". It is the ⓘ Overview page, then the two-pages icon at the top right. The `/copy` link failed in a window that was signed out. Retest `/copy` signed in (step 1 below).
3. Google's "hasn't verified this app" screen (Advanced → Go to … (unsafe) → Allow) needed hand-holding three times.
4. The pair-code box did not appear until a reload. `waiting` polls only once `pairing` is set, and an added-but-unpaired row never polls.
5. Right after connecting, the row read "last mail: nothing yet / No dry run counted yet", which looks like failure.
6. "Re-pair", "dry run" and "Reset count" are jargon.
7. Going from dry to live means editing a Script Property (MAIL_MODE) in every copy. No user will find that.
8. The LinkedIn alerts row offers "Set up the Gmail script", but the paired script already forwards LinkedIn alerts.

## Do
1. Check that `https://script.google.com/d/<ID>/copy` offers "Make a copy" when signed in. Playwright needs a Google sign-in, so if you can't test it, keep `/edit`. Also check whether `?authuser=<address>` on the script link opens it as that account. Use it per row only if it demonstrably works.
2. Each row gets a step tracker driven by fields the api already returns: **Copy → Run → Code → Connected**. Only the current step shows its action, with the script link on the row. The Run step has a "?" holding the unverified-app steps (Advanced → Go to "Copy of Wavelength Gmail" (unsafe) → Allow) and "sign in as <this address> in that tab".
3. Poll while any row has an address and no `paired_at`, or an open `repair_until`. Every 5 s for at most 15 min is fine. The code box should appear by itself.
4. After connecting: "Connected · first check by HH:MM" (the 15-minute trigger), then counts once they arrive.
5. Plain labels of 3 words or fewer, with detail behind "?". Re-pair becomes "Move to new copy"; dry run becomes "Counting only"; Reset count becomes "Recount".
6. **Go live from the page.** Dry posts already send the full fields to /mail/events with `X-Wavelength-Dry-Run: 1`. Add a per-account `live` flag. The owner flips it in the row ("Start reading", with a confirmation that says what is kept). The api then treats that account's dry-run posts as live. No script change, so existing copies keep working. Check with the api's mail tests that this doesn't double-count or break the resend path. If it can't be done safely server-side, stop and report rather than changing the script.
7. The LinkedIn alerts row: if a paired Gmail account exists, show "via <label>" and its received count instead of a second setup. Read LinkedInAlerts.tsx first.
8. "Add another Gmail" stays one click from a connected row while under 3 accounts.

## Constraints
- Files: web/src/components/jobs/{GmailAccounts,Connections,LinkedInAlerts}.tsx, their tests, and services/api for the `live` flag (store, core email_token/mail, routes plus tests). Leave the legacy token path alone.
- Never put the owner's addresses in fixtures, shots or commits. Use name@example.com. Shots go in sample mode at the real column width (~400 px) and on mobile, under .tsf/review/gmail-connect/.
- Verify: `make test-web test-go`, then the shots. Commit on lane/jobs; report a `ready` line to the Lead.
