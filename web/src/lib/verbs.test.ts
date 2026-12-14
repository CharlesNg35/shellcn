import { describe, expect, it } from "vitest";
import { pastParticiple } from "./verbs";

describe("pastParticiple", () => {
  it("inflects known verbs whatever their case", () => {
    expect(pastParticiple("Delete")).toBe("deleted");
    expect(pastParticiple("stop")).toBe("stopped");
    expect(pastParticiple("Force remove")).toBe("force-removed");
  });

  it("reads a 'New' label as a creation", () => {
    expect(pastParticiple("New")).toBe("created");
  });

  it("has no form for a verb it does not know", () => {
    expect(pastParticiple("Inspect")).toBeNull();
    expect(pastParticiple("Cancel the running query of")).toBeNull();
  });
});
