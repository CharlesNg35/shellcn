import { describe, expect, it, vi } from "vitest";
import { SearchAddon } from "@xterm/addon-search";
import { routeAddonRefreshes } from "./useTerminalSearch";

describe("search addon refresh routing", () => {
  it("finds the addon's own refresh hook, so a regex refresh can be probed", () => {
    const addon = new SearchAddon();
    const regexRefresh = vi.fn();
    expect(routeAddonRefreshes(addon, () => true, regexRefresh)).toBe(true);

    (addon as unknown as { _updateMatches(): void })._updateMatches();
    expect(regexRefresh).toHaveBeenCalledTimes(1);
  });
});
