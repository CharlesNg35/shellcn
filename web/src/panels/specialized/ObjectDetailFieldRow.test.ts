import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { ColumnType, type ObjectDetailField } from "@/types/projection";
import ObjectDetailFieldRow from "./ObjectDetailFieldRow.vue";

function row(field: ObjectDetailField, record: Record<string, unknown>) {
  return mount(ObjectDetailFieldRow, { props: { field, record } });
}

describe("ObjectDetailFieldRow", () => {
  it("renders a bool field as an icon with a readable word", () => {
    const w = row(
      { key: "readOnly", label: "Read only", type: ColumnType.Bool },
      { readOnly: true },
    );
    const bool = w.get("[data-bool]");
    expect(bool.attributes("data-value")).toBe("true");
    expect(bool.text()).toBe("Yes");
    expect(w.text()).not.toContain("true");
  });

  it("prints a rounded percent", () => {
    const w = row(
      { key: "usage", label: "Usage", type: ColumnType.Percent },
      { usage: 3.3112582781456954 },
    );
    expect(w.get("dd").text()).toBe("3.3%");
  });

  it("keeps only dt and dd inside the row group", () => {
    const w = row({ key: "host", label: "Host", copy: true }, { host: "db1" });
    const children = [...w.element.children].map((c) => c.tagName);
    expect(new Set(children)).toEqual(new Set(["DT", "DD"]));
  });

  it("offers copy right after every plain value, on the same reveal rule", () => {
    const copyButton = (w: ReturnType<typeof row>) =>
      w.find('button[aria-label^="Copy"]');
    for (const field of [
      { key: "host", label: "Host", copy: true },
      { key: "host", label: "Host" },
    ] as ObjectDetailField[]) {
      const w = row(field, { host: "db1" });
      const button = copyButton(w);
      expect(button.exists()).toBe(true);
      expect(button.classes().join(" ")).toContain(
        "[@media(hover:hover)]:opacity-0",
      );
      // The button shares the value's cell, so it sits beside the value.
      expect(button.element.closest("dd")?.textContent).toContain("db1");
    }
    for (const [field, record] of [
      [{ key: "v", label: "V" }, { v: null }],
      [{ key: "v", label: "V", type: ColumnType.Bool }, { v: true }],
      [{ key: "v", label: "V", type: "badge" }, { v: "running" }],
    ] as [ObjectDetailField, Record<string, unknown>][]) {
      expect(copyButton(row(field, record)).exists()).toBe(false);
    }
  });

  it("shows the declared empty text in muted type for a missing value", () => {
    const w = row(
      {
        key: "q",
        label: "Query",
        type: ColumnType.Duration,
        emptyText: "None running",
      },
      { q: null },
    );
    const dd = w.get("dd span");
    expect(dd.text()).toBe("None running");
    expect(dd.classes()).toContain("text-muted-color");
  });
});
