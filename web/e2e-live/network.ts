import type { Page } from "@playwright/test";

export interface NetworkProfile {
  latencyMs: number;
  downloadKbps: number;
  uploadKbps: number;
}

export const fast3g: NetworkProfile = {
  latencyMs: 150,
  downloadKbps: 1600,
  uploadKbps: 750,
};

export const slow3g: NetworkProfile = {
  latencyMs: 400,
  downloadKbps: 400,
  uploadKbps: 400,
};

// Chromium-only: throttles the page's network until the returned restore runs.
export async function throttle(
  page: Page,
  profile: NetworkProfile,
): Promise<() => Promise<void>> {
  const cdp = await page.context().newCDPSession(page);
  const kbps = (n: number) => (n * 1024) / 8;
  await cdp.send("Network.enable");
  await cdp.send("Network.emulateNetworkConditions", {
    offline: false,
    latency: profile.latencyMs,
    downloadThroughput: kbps(profile.downloadKbps),
    uploadThroughput: kbps(profile.uploadKbps),
  });
  return async () => {
    await cdp.send("Network.emulateNetworkConditions", {
      offline: false,
      latency: 0,
      downloadThroughput: -1,
      uploadThroughput: -1,
    });
    await cdp.detach();
  };
}

// Takes the browser offline (open sockets included) until the restore runs.
export async function goOffline(page: Page): Promise<() => Promise<void>> {
  await page.context().setOffline(true);
  return () => page.context().setOffline(false);
}
