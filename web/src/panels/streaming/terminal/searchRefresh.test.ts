import { describe, expect, it, vi } from "vitest";
import { Terminal } from "@xterm/xterm";
import { SearchAddon } from "@xterm/addon-search";
import { routeAddonRefreshes } from "./useTerminalSearch";

describe("search addon refresh routing", () => {
  it("routes the refresh the addon runs after output, so a regex refresh can be probed", async () => {
    const term = new Terminal({ allowProposedApi: true });
    const addon = new SearchAddon();
    term.loadAddon(addon);
    const regexRefresh = vi.fn();
    expect(routeAddonRefreshes(addon, () => true, regexRefresh)).toBe(true);

    await new Promise<void>((done) => term.write("output\r\n", done));
    expect(regexRefresh).toHaveBeenCalled();
    term.dispose();
  });
});
