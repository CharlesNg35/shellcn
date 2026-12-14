import { afterEach, describe, expect, it, vi } from "vitest";
import { computed, defineComponent, ref } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import type { Column as ColumnSpec, Row } from "@/types/projection";
import { installFetch } from "@/test/fetchMock";
import GridRow from "./GridRow.vue";
import { provideGrid, type GridContext } from "./gridContext";
import { useCellReveal, type CellReveal } from "../cells/useCellReveal";

afterEach(() => vi.unstubAllGlobals());

const noReveal: CellReveal = {
  canReveal: () => false,
  revealedValue: () => undefined,
  revealing: () => false,
  toggle: async () => {},
};

const binding = { style: {}, head: {}, cell: {} };

function context(reveal: CellReveal = noReveal): GridContext {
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
    matchFor: () => null,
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
    reveal,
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

describe("GridRow redacted cell", () => {
  it("reveals one cell through its audited route and hides it again", async () => {
    setActivePinia(createPinia());
    const urls: string[] = [];
    installFetch((url) => {
      urls.push(url);
      return { body: { value: "s3cret" } };
    });
    const secretCols: ColumnSpec[] = [
      {
        key: "token",
        label: "Token",
        redacted: true,
        reveal: "x.token.reveal",
        revealParams: { name: "${record.name}" },
      },
    ];
    const secretRow: Row = { id: 1, name: "alpha", token: "********" };
    const w = mount(
      defineComponent({
        components: { GridRow },
        setup() {
          provideGrid(
            context(
              useCellReveal({
                connectionId: () => "c1",
                context: () => ({}),
                rid: (r) => String(r.id),
                rows: ref([secretRow]),
              }),
            ),
          );
          return { secretRow, secretCols };
        },
        template: `<table><tbody><GridRow :row="secretRow" rid="1" :position="2" :columns="secretCols" :selected="false" :menu-open="false" :editing-key="null" /></tbody></table>`,
      }),
    );
    const button = () => w.get('[data-test="cell-reveal"]');
    expect(w.text()).toContain("********");
    expect(button().attributes("aria-label")).toBe("Reveal Token");

    await button().trigger("click");
    await flushPromises();
    expect(urls).toHaveLength(1);
    expect(urls[0]).toContain("x.token.reveal");
    expect(urls[0]).toContain("p.name=alpha");
    expect(w.text()).toContain("s3cret");
    expect(button().attributes("aria-pressed")).toBe("true");

    await button().trigger("click");
    expect(w.text()).not.toContain("s3cret");
    expect(urls).toHaveLength(1);
    w.unmount();
  });
});
