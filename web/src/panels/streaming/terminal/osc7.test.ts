import { describe, expect, it } from "vitest";
import { parseOsc7, SHELL_INTEGRATION } from "./osc7";

const path = (data: string) => parseOsc7(data)?.path ?? null;

describe("parseOsc7", () => {
  it("keeps the host and the decoded path of a file URL", () => {
    expect(parseOsc7("file://Web-1/home/ops/my%20app")).toEqual({
      host: "web-1",
      path: "/home/ops/my app",
    });
    expect(parseOsc7("file:///tmp")).toEqual({ host: "", path: "/tmp" });
  });

  it("takes an unencoded path as sent and decodes only once", () => {
    expect(path("file:///srv/50%")).toBe("/srv/50%");
    expect(path("file:///srv/a%2520b")).toBe("/srv/a%20b");
  });

  it("leaves the query and fragment out of the path", () => {
    expect(path("file:///tmp/a?x=1#frag")).toBe("/tmp/a");
    expect(path("file:///tmp/b#top")).toBe("/tmp/b");
    expect(path("file:///tmp/what%3F")).toBe("/tmp/what?");
  });

  it("ignores anything that is not a file URL", () => {
    expect(parseOsc7("http://x/y")).toBeNull();
    expect(parseOsc7("file://host-only")).toBeNull();
    expect(parseOsc7("file:relative")).toBeNull();
  });

  it("rejects control and bidi characters that could spoof the breadcrumb", () => {
    for (const bad of [
      "file:///a%0Ab",
      "file:///a%7Fb",
      "file:///tmp/a%C2%9Bb",
      "file:///tmp/%E2%80%AEtxt.exe",
      "file:///tmp/%E2%81%A6x",
      "file://ev\u202eil/tmp",
      "file://db\u009b01/tmp",
    ])
      expect(parseOsc7(bad)).toBeNull();
    expect(parseOsc7(`file:///${"a".repeat(5000)}`)).toBeNull();
  });
});

describe("shell integration", () => {
  it("is one line that stays out of history and names no host", () => {
    expect(SHELL_INTEGRATION.startsWith(" ")).toBe(true);
    expect(SHELL_INTEGRATION).not.toContain("\n");
    expect(SHELL_INTEGRATION).toContain("file://%s");
  });

  it("runs after a prompt hook already there, which may name the host", () => {
    expect(SHELL_INTEGRATION).toContain(
      "PROMPT_COMMAND=${PROMPT_COMMAND:+$PROMPT_COMMAND$'\\n'}__shellcn_osc7",
    );
    expect(SHELL_INTEGRATION).toContain(
      "eval 'PROMPT_COMMAND+=(__shellcn_osc7)'",
    );
    expect(SHELL_INTEGRATION).toContain(
      "precmd_functions=(${precmd_functions:#__shellcn_osc7} __shellcn_osc7)",
    );
  });
});
