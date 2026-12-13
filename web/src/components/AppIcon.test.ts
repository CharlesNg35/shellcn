import { describe, it, expect, vi } from "vitest";
import { mount } from "@vue/test-utils";
import AppIcon from "./AppIcon.vue";
import {
  cachedLucideIcon,
  iconExists,
  loadLucideIcon,
  toPascalCase,
} from "./lucideIconRegistry";

describe("lucideIconRegistry", () => {
  it("normalizes any separator/casing to Lucide PascalCase", () => {
    for (const input of [
      "ellipsis-vertical",
      "EllipsisVertical",
      "Ellipsis Vertical",
      "ellipsis_vertical",
      "ellipsisVertical",
    ]) {
      expect(toPascalCase(input)).toBe("EllipsisVertical");
    }
    expect(toPascalCase("trash-2")).toBe("Trash2");
  });

  it("knows real Lucide names and rejects unknown ones", async () => {
    expect(await iconExists("ellipsis-vertical")).toBe(true);
    expect(await iconExists("Terminal")).toBe(true);
    expect(await iconExists("no-such-glyph")).toBe(false);
  });

  it("bundles core icons and fetches any other icon on demand", async () => {
    expect(cachedLucideIcon("terminal")).toBeDefined();
    expect(cachedLucideIcon("rocket")).toBeUndefined();
    const rocket = await loadLucideIcon("rocket");
    expect(rocket).toBeDefined();
    expect(cachedLucideIcon("Rocket")).toBe(rocket);
  });

  it("resolves renamed and suffixed names through Lucide's aliases", async () => {
    const pen = await loadLucideIcon("square-pen");
    expect(pen).toBeDefined();
    expect(await loadLucideIcon("edit")).toBe(pen);
    expect(await loadLucideIcon("SquarePenIcon")).toBe(pen);
  });
});

describe("AppIcon", () => {
  it("renders a Lucide icon as inline svg", () => {
    const w = mount(AppIcon, {
      props: { icon: { type: "lucide", value: "terminal" } },
    });
    expect(w.find("svg").exists()).toBe(true);
  });

  it("resolves any-cased name the same way", () => {
    for (const value of ["ellipsis-vertical", "EllipsisVertical"]) {
      const w = mount(AppIcon, { props: { icon: { type: "lucide", value } } });
      expect(w.find("svg").exists()).toBe(true);
    }
  });

  it("holds the box with the fallback glyph while a lazy icon loads", async () => {
    const w = mount(AppIcon, {
      props: { icon: { type: "lucide", value: "anchor" }, size: 20 },
    });
    expect(w.attributes("style")).toContain("width: 20px");
    expect(w.find("svg").classes()).toContain("opacity-30");
    await vi.waitFor(() =>
      expect(w.find("svg").classes()).toContain("lucide-anchor"),
    );
    expect(w.find("svg").classes()).not.toContain("opacity-30");
  });

  it("settles an unknown name on the fallback glyph", async () => {
    const w = mount(AppIcon, {
      props: { icon: { type: "lucide", value: "no-such-glyph-2" } },
    });
    await vi.waitFor(() =>
      expect(w.find("svg").classes()).not.toContain("opacity-30"),
    );
    expect(w.find("svg").classes()).toContain("lucide-circle");
  });

  it("renders emoji as text", () => {
    const w = mount(AppIcon, {
      props: { icon: { type: "emoji", value: "🐳" } },
    });
    expect(w.text()).toContain("🐳");
  });

  it("renders an https url as an image", () => {
    const w = mount(AppIcon, {
      props: { icon: { type: "url", value: "https://x/i.svg" } },
    });
    expect(w.find("img").attributes("src")).toBe("https://x/i.svg");
  });

  it("renders a data: base64 image", () => {
    const w = mount(AppIcon, {
      props: {
        icon: { type: "base64", value: "data:image/svg+xml;base64,AAA" },
      },
    });
    expect(w.find("img").exists()).toBe(true);
  });

  it("falls back to a Lucide icon for an unsafe url or unknown name", () => {
    expect(
      mount(AppIcon, {
        props: { icon: { type: "url", value: "javascript:alert(1)" } },
      })
        .find("svg")
        .exists(),
    ).toBe(true);
    expect(
      mount(AppIcon, {
        props: { icon: { type: "lucide", value: "no-such-glyph" } },
      })
        .find("svg")
        .exists(),
    ).toBe(true);
  });

  it("renders sanitized inline svg into an isolated shadow root", async () => {
    const w = mount(AppIcon, {
      props: {
        icon: {
          type: "svg",
          value:
            '<svg viewBox="0 0 24 24"><style>.st0{fill:red}</style><circle class="st0" r="8"/></svg>',
        },
      },
    });
    const shadow = await vi.waitFor(() => {
      const root = (w.find("span.app-icon-svg").element as HTMLElement)
        .shadowRoot;
      expect(root?.innerHTML).toContain("<svg");
      return root!;
    });
    expect(shadow.innerHTML).toContain("<svg");
    expect(shadow.innerHTML).toContain("circle");
    expect(shadow.innerHTML).toContain(".st0");
    expect(w.html()).not.toContain(".st0");
  });

  it("strips scripts/handlers from inline svg before it reaches the shadow root (XSS guard)", async () => {
    const w = mount(AppIcon, {
      props: {
        icon: {
          type: "svg",
          value:
            '<svg onload="alert(1)"><script>alert(2)</script><circle r="8"/></svg>',
        },
      },
    });
    const html = await vi.waitFor(() => {
      const root = (w.find("span.app-icon-svg").element as HTMLElement)
        .shadowRoot;
      expect(root?.innerHTML).toContain("circle");
      return root!.innerHTML;
    });
    expect(html).not.toContain("onload");
    expect(html).not.toContain("<script");
    expect(html).not.toContain("alert");
  });

  it("falls back for empty svg markup", () => {
    const w = mount(AppIcon, { props: { icon: { type: "svg", value: "" } } });
    expect(w.find("svg").exists()).toBe(true);
  });

  it("falls back when no icon is provided", () => {
    const w = mount(AppIcon, { props: { icon: null } });
    expect(w.find("svg").exists()).toBe(true);
    expect(w.find("img").exists()).toBe(false);
  });

  it("uses the shared loading glyph when loading", () => {
    const w = mount(AppIcon, {
      props: { icon: { type: "emoji", value: "🐳" }, loading: true },
    });
    expect(w.text()).not.toContain("🐳");
    expect(w.find("svg").exists()).toBe(true);
    expect(w.find("svg").classes()).toContain("animate-spin");
  });
});

describe("AppIcon labels", () => {
  it("exposes a labelled icon as an image so the label is allowed", () => {
    const w = mount(AppIcon, {
      props: { icon: { type: "lucide", value: "pin" } },
      attrs: { "aria-label": "Pinned" },
    });
    expect(w.attributes("role")).toBe("img");
    expect(w.attributes("aria-label")).toBe("Pinned");
    const plain = mount(AppIcon, {
      props: { icon: { type: "lucide", value: "pin" } },
    });
    expect(plain.attributes("role")).toBeUndefined();
  });
});
