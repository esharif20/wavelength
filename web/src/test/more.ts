import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

/** The Profile page folds setup (alerts, calendar, notifications, Taste) behind "More" buttons: open them all. */
export async function openMore() {
  const u = userEvent.setup();
  for (const b of await screen.findAllByRole("button", { name: /^More/ })) if (b.getAttribute("aria-expanded") === "false") await u.click(b);
}
