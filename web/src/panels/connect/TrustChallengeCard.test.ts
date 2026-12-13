import { describe, it, expect } from "vitest";
import { mount } from "@vue/test-utils";
import TrustChallengeCard from "./TrustChallengeCard.vue";

describe("TrustChallengeCard", () => {
  it("labels a first-use fingerprint once, leaving the algorithm to the value", () => {
    const w = mount(TrustChallengeCard, {
      props: {
        challenge: {
          field: "host_key",
          kind: "host key",
          value: "SHA256:AbCdEf0123456789",
        },
        canTrust: true,
      },
      global: { stubs: { AppIcon: true } },
    });
    const text = w.text();
    expect(text).toContain("Fingerprint");
    expect(text).toContain("SHA256:AbCdEf0123456789");
    expect(text).not.toContain("SHA-256 fingerprint");
  });
});
