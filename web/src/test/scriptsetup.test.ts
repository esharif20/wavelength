import { describe, expect, it } from "vitest";
import { scriptSetupUrl, SETUP_DOC_URL } from "../components/jobs/GmailAccounts";

// The "Open setup" link: the owner's shared Apps Script copy link when the
// build sets VITE_GMAIL_SCRIPT_URL, else the written setup steps.
describe("scriptSetupUrl", () => {
  it("uses the configured Apps Script link", () => {
    expect(scriptSetupUrl("https://script.google.com/d/1AbC_x-9/copy")).toBe("https://script.google.com/d/1AbC_x-9/copy");
    expect(scriptSetupUrl("  https://script.google.com/home/projects/1AbC/copy ")).toBe("https://script.google.com/home/projects/1AbC/copy");
  });
  it("falls back to SETUP.md when unset or not an https script.google.com link", () => {
    expect(SETUP_DOC_URL).toMatch(/^https:\/\/github\.com\/.+\/tools\/gmail-linkedin\/SETUP\.md$/);
    for (const v of [undefined, "", "http://script.google.com/d/1/copy", "https://script.google.com.evil.test/d/1/copy", "javascript:alert(1)", "https://example.com/copy"]) {
      expect(scriptSetupUrl(v)).toBe(SETUP_DOC_URL);
    }
  });
});
