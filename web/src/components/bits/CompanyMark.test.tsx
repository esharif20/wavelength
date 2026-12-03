import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { CompanyMark, MatchBadge, RoleBadge, SourceMark, matchLevel } from "./CompanyMark";

describe("CompanyMark", () => {
  it("draws a monogram with no image when the source sent no logo", () => {
    const { container } = render(<CompanyMark name="Ferrous Labs" />);
    expect(container.querySelector("img")).toBeNull();
    expect(container.textContent).toBe("FL");
  });
  it("uses only the https logo the source gave, never a lookup service", () => {
    const { container } = render(<CompanyMark name="Ferrous Labs" logo="https://boards.example/ferrous.png" />);
    expect(container.querySelector("img")?.getAttribute("src")).toBe("https://boards.example/ferrous.png");
    const http = render(<CompanyMark name="Ferrous Labs" logo="http://x/y.png" />);
    expect(http.container.querySelector("img")).toBeNull();
  });
  it("names the match from the score against the bar", () => {
    expect(matchLevel(0.8, 0.69)).toBe("strong");
    expect(matchLevel(0.7, 0.69)).toBe("good");
    expect(matchLevel(0.64, 0.69)).toBe("stretch");
    expect(matchLevel(0.5, 0.69)).toBe("below");
    render(<MatchBadge score={0.5} bar={0.69} />);
    expect(screen.getByText("Below your bar")).toBeTruthy();
  });
  it("shows a role badge only when the title states a level, and a named source", () => {
    const { container } = render(<><RoleBadge title="Backend Engineer" /><RoleBadge title="Graduate Software Engineer" /><SourceMark source="lever" /></>);
    expect(container.textContent).toContain("Graduate");
    expect(container.textContent).not.toContain("No level");
    expect(container.textContent).toContain("Lever");
  });
});
