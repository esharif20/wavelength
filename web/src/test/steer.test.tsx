import { render, screen, act, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { patches } from "./server";
import { SteerView } from "../components/SteerView";
import { SessionProvider } from "../lib/session";
import { devAuth } from "../lib/auth";
import type { LiveSource } from "../lib/feed";
import { delivery, sub } from "./fixtures";

const live: LiveSource = {
  deliveries: (_w, cb) => { cb([delivery]); return () => {}; },
  runs: (cb) => { cb([]); return () => {}; },
};

function setup() {
  patches.length = 0;
  return render(
    <SessionProvider auth={devAuth} live={live}>
      <SteerView sub={sub} />
    </SessionProvider>,
  );
}

describe("Steer + Feed", () => {
  it("debounces weight changes into one PATCH, then shows the replay preview", async () => {
    setup();
    const slider = await screen.findByRole("slider", { name: "Practical implementation" });
    slider.focus();
    // No delay between keys: the 150 ms debounce must see all three, even on a loaded test machine.
    const u = userEvent.setup({ delay: null });
    await u.keyboard("{ArrowRight}{ArrowRight}{ArrowRight}");
    await waitFor(() => expect(patches).toHaveLength(1));
    expect(patches[0]).toMatchObject({ weights: { practical: 0.15 } });
    expect(await screen.findByText("Replay hit")).toBeInTheDocument();
    expect(screen.getByRole("status", { name: "Save status" })).toHaveTextContent("index v4");
  });

  it("keeps weights inside the Concept's max", async () => {
    setup();
    const slider = await screen.findByRole("slider", { name: "Security" });
    slider.focus();
    await userEvent.setup().keyboard("{End}{ArrowRight}");
    expect(slider).toHaveAttribute("aria-valuenow", "0.5");
  });

  it("explains a delivery: score line, base plus Concept contributions summing to the score", async () => {
    setup();
    expect(await screen.findByText("Matched 0.71 ≥ threshold 0.62")).toBeInTheDocument();
    const list = screen.getByRole("list", { name: "Contributions" });
    expect(list).toHaveTextContent("Subscription text");
    await waitFor(() => expect(list).toHaveTextContent("Practical implementation"));
    expect(list).toHaveTextContent("0.710");
  });

  it("shows route and hop timings, labelling the slow hop as a possible cold start", async () => {
    setup();
    await screen.findByText("Matched 0.71 ≥ threshold 0.62");
    await userEvent.setup().click(screen.getByRole("tab", { name: "Route" }));
    expect(screen.getByText(/embedded → routed/)).toBeInTheDocument();
    expect(screen.getByText("possible cold start")).toBeInTheDocument();
    expect(screen.getByText(/3700 ms end to end/)).toBeInTheDocument();
  });
});

// keep act import used for React 19 strictness in future tests
void act;
