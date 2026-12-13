import { describe, expect, it } from "vitest";
import { computed, defineComponent, ref } from "vue";
import { mount } from "@vue/test-utils";
import type { Column as ColumnSpec, Row } from "@/types/projection";
import GridRow from "./GridRow.vue";
import { provideGrid, type GridContext } from "./gridContext";

const binding = { style: {}, head: {}, cell: {} };

function context(): GridContext {
  const fixed = computed(() => binding);
  return {
    columnBinding: () => binding,
    selectBinding: fixed,
    deleteBinding: fixed,
    detailBinding: fixed,
    inlineBinding: fixed,
    menuBinding: fixed,
    selectable: ref(true),
    showDelete: ref(false),
    showDetail: ref(false),
    showMenu: ref(true),
    inlineActions: computed(() => []),
    inlineBusy: () => null,
    runInline: () => {},
    staged: ref(false),
    rid: (row) => String(row.id),
    rowClass: () => "",
    cellClass: () => "",
    display: (row, col) => String(row[col.key]),
    fitText: (row, col) => String(row[col.key]),
    iconCell: () => null,
    linkRef: () => null,
    openLink: () => {},
    canJsonEditCell: () => false,
    openJsonEdit: () => {},
    canDelete: () => false,
    isDeleted: () => false,
    onDeleteClick: () => {},
    openDetail: () => {},
    onRowMenuButton: () => {},
    toggleInSelection: () => {},
    toggleTree: () => {},
    loadMoreTree: () => {},
    editor: {
      editing: ref(null),
      draft: ref(null),
      isEditing: () => false,
      start: () => {},
      complete: async () => {},
      cancel: () => {},
      onKeydown: () => {},
    },
  };
}

const columns: ColumnSpec[] = [{ key: "name", label: "Name" }];
const row: Row = { id: 1, name: "alpha" };

function mountRow(lite: boolean, cols = columns, data = row) {
  return mount(
    defineComponent({
      components: { GridRow },
      props: { lite: Boolean },
      setup() {
        provideGrid(context());
        return { row: data, columns: cols };
      },
      template: `<table><tbody><GridRow :row="row" rid="1" :position="2" :columns="columns" :selected="false" :menu-open="false" :editing-key="null" :lite="lite" /></tbody></table>`,
    }),
    { props: { lite } },
  );
}

const menu = '[data-test="row-menu-button"]';

describe("GridRow", () => {
  it("renders the cell text and the row menu at rest", () => {
    const w = mountRow(false);
    expect(w.text()).toContain("alpha");
    expect(w.find(menu).exists()).toBe(true);
  });

  it("mounts without row buttons while scrolling and adds them when it pauses", async () => {
    const w = mountRow(true);
    expect(w.text()).toContain("alpha");
    expect(w.find(menu).exists()).toBe(false);
    expect(w.find('input[type="checkbox"]').exists()).toBe(false);
    await w.setProps({ lite: false });
    expect(w.find(menu).exists()).toBe(true);
    expect(w.find('input[type="checkbox"]').exists()).toBe(true);
  });

  it("keeps the buttons of a row already on screen when scrolling starts", async () => {
    const w = mountRow(false);
    await w.setProps({ lite: true });
    expect(w.find(menu).exists()).toBe(true);
  });

  it("shows a list column as chips, folding the rest into a +N chip", () => {
    const roles: ColumnSpec[] = [
      { key: "roles", label: "Roles", type: "list" },
    ];
    const w = mountRow(false, roles, {
      id: 1,
      roles: ["admin", "reader", "writer", "audit", "ops"],
    });
    expect(w.text()).toContain("admin");
    expect(w.text()).toContain("writer");
    expect(w.find("[aria-hidden='true']").text()).toBe("+2");
    expect(w.find(".sr-only").text()).toBe("2 more: audit, ops");
    expect(w.find("[data-list-chips]").attributes("title")).toBe(
      "admin, reader, writer, audit, ops",
    );
  });
});
