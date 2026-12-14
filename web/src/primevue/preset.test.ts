import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import Checkbox from "primevue/checkbox";
import RadioButton from "primevue/radiobutton";
import ToggleSwitch from "primevue/toggleswitch";
import PrimeVue from "primevue/config";
import Tabs from "primevue/tabs";
import TabList from "primevue/tablist";
import Tab from "primevue/tab";
import Tree from "primevue/tree";
import Select from "primevue/select";
import MultiSelect from "primevue/multiselect";
import AutoComplete from "primevue/autocomplete";
import Password from "primevue/password";
import InputText from "primevue/inputtext";
import ContextMenu from "primevue/contextmenu";
import TieredMenu from "primevue/tieredmenu";
import { nextTick } from "vue";
import {
  dialogScrollRegion,
  opsUsageCaption,
  opsUsageRow,
  primeVuePassthrough,
} from "./preset";

const treeToggle = () =>
  String(
    (primeVuePassthrough.tree.nodeToggleButton as { class: string }).class,
  );

describe("primeVuePassthrough", () => {
  it("hides the native clear button of search inputs", () => {
    const wrapper = mount(InputText, { attrs: { type: "search" } });
    expect(wrapper.find("input").classes()).toContain(
      "[&::-webkit-search-cancel-button]:appearance-none",
    );
  });

  it("styles checked toggles using the state emitted on the slider", () => {
    const wrapper = mount(ToggleSwitch, { props: { modelValue: true } });

    expect(
      wrapper.find('input[role="switch"]').attributes("checked"),
    ).toBeDefined();
    expect(
      wrapper.find('[data-pc-section="slider"]').attributes("data-p"),
    ).toBe("checked");
    expect(wrapper.find('[data-pc-section="slider"]').classes()).toContain(
      "data-[p~=checked]:bg-primary-500",
    );
  });

  it("styles checked checkbox boxes using the state emitted on the box", () => {
    const wrapper = mount(Checkbox, {
      props: { binary: true, modelValue: true },
    });

    expect(
      wrapper.find('input[type="checkbox"]').attributes("checked"),
    ).toBeDefined();
    expect(wrapper.find('[data-pc-section="box"]').attributes("data-p")).toBe(
      "checked",
    );
    expect(wrapper.find('[data-pc-section="box"]').classes()).toContain(
      "data-[p~=checked]:bg-primary-500",
    );
  });

  it("rings the drawn box of a checkbox, radio or switch on keyboard focus", () => {
    for (const [component, drawn] of [
      [Checkbox, "box"],
      [RadioButton, "box"],
      [ToggleSwitch, "slider"],
    ] as const) {
      const wrapper = mount(component, { props: { modelValue: false } });
      expect(wrapper.find("input").classes()).toContain("peer");
      expect(wrapper.find(`[data-pc-section="${drawn}"]`).classes()).toContain(
        "peer-focus-visible:ring-2",
      );
      wrapper.unmount();
    }
  });

  it("fills a partly checked checkbox like a checked one", () => {
    const wrapper = mount(Checkbox, {
      props: { binary: true, modelValue: false, indeterminate: true },
    });

    const root = wrapper.find('[data-pc-name="checkbox"]');
    expect(root.attributes("data-p-indeterminate")).toBe("true");
    expect(root.classes()).toContain("group/checkbox");
    expect(wrapper.find('[data-pc-section="box"]').classes()).toContain(
      "group-data-[p-indeterminate=true]/checkbox:bg-primary-500",
    );
  });

  it("defines baseline styles for common PrimeVue components", () => {
    for (const key of [
      "badge",
      "card",
      "datepicker",
      "divider",
      "drawer",
      "message",
      "panel",
      "progressspinner",
      "radiobutton",
      "skeleton",
      "slider",
      "tag",
      "toast",
      "toolbar",
    ]) {
      expect(primeVuePassthrough).toHaveProperty(key);
    }
    expect(primeVuePassthrough.directives).toHaveProperty("tooltip");
  });

  it("keeps progress bars shrinkable inside narrow panel layouts", () => {
    expect(primeVuePassthrough.progressbar.root).toContain("block");
    expect(primeVuePassthrough.progressbar.root).toContain("min-w-0");
    expect(primeVuePassthrough.progressbar.root).toContain("max-w-full");
    expect(primeVuePassthrough.progressbar.value).toContain("min-w-0");
    expect(primeVuePassthrough.progressbar.value).toContain("max-w-full");
    expect(opsUsageRow).toContain("grid-cols-1");
    expect(opsUsageRow).toContain("minmax(0,1fr)");
    expect(opsUsageRow).not.toContain("minmax(10rem");
    expect(opsUsageRow).not.toContain("minmax(12rem");
    expect(opsUsageCaption).toContain("flex-wrap");
  });

  it("keeps tab navigation visible while tab panels scroll", () => {
    expect(primeVuePassthrough.tabs.root).toContain("min-w-0");
    expect(primeVuePassthrough.tablist.root).toContain("sticky");
    expect(primeVuePassthrough.tablist.root).toContain("top-0");
    expect(primeVuePassthrough.tablist.root).toContain("overflow-hidden");
    expect(primeVuePassthrough.tablist.root).toContain("backdrop-blur");
    expect(primeVuePassthrough.tablist.content).toContain("overflow-x-auto");
    expect(primeVuePassthrough.tablist.content).toContain(
      "[scrollbar-width:none]",
    );
    expect(primeVuePassthrough.tablist.tabList).toContain("flex-nowrap");
    expect(primeVuePassthrough.tablist.tabList).toContain("pl-1");
    expect(primeVuePassthrough.tablist.tabList).toContain("after:w-8");
    expect(primeVuePassthrough.tablist.tabList).not.toContain("pr-9");
    expect(primeVuePassthrough.tab.root).toContain("shrink-0");
    expect(primeVuePassthrough.tab.root).toContain("whitespace-nowrap");
    expect(primeVuePassthrough.tablist.prevButton).toContain("absolute");
    expect(primeVuePassthrough.tablist.prevButton).toContain("left-0");
    expect(primeVuePassthrough.tablist.nextButton).toContain("right-0");
  });

  it("does not globally cap tree height", () => {
    expect(
      (primeVuePassthrough.tree.root as { class: string }).class,
    ).toContain("p-2");
    expect(primeVuePassthrough.tree).not.toHaveProperty("wrapper");
  });

  it("keeps tree spacing aligned with the compact navigation tree", () => {
    expect(primeVuePassthrough.tree).not.toHaveProperty("rootChildren");
    expect(primeVuePassthrough.tree.nodeContent).toContain("gap-1.5");
    expect(primeVuePassthrough.tree.nodeContent).toContain("px-2");
    expect(primeVuePassthrough.tree.nodeContent).toContain("py-1.5");
    expect(treeToggle()).toContain("h-5");
    expect(treeToggle()).toContain("w-5");
    expect(primeVuePassthrough.tree.nodeChildren).toBe("pl-3");
    expect(primeVuePassthrough.tree.nodeChildren).not.toContain("ml-4");
    expect(primeVuePassthrough.tree.nodeChildren).not.toContain("border-l");
    expect(primeVuePassthrough.tree).not.toHaveProperty("nodeToggleIcon");
  });

  it("keeps tree leaf toggles hidden without adding fallback icon spacing", () => {
    expect(treeToggle()).toContain("data-[p-leaf=true]:invisible");
    expect(primeVuePassthrough.tree).not.toHaveProperty("nodeIcon");

    const wrapper = mount(Tree, {
      props: {
        value: [
          { key: "branch", label: "Branch", leaf: false },
          { key: "leaf", label: "Leaf", leaf: true },
        ],
      },
      global: {
        plugins: [[PrimeVue, { unstyled: true, pt: primeVuePassthrough }]],
      },
    });

    const toggles = wrapper.findAll('[data-pc-section="nodetogglebutton"]');
    expect(toggles[0].attributes("data-p-leaf")).toBe("false");
    expect(toggles[1].attributes("data-p-leaf")).toBe("true");
    expect(toggles.map((t) => t.attributes("aria-hidden"))).toEqual([
      "true",
      "true",
    ]);
    const items = wrapper.findAll('[role="treeitem"]');
    expect(items.map((i) => i.attributes("aria-label"))).toEqual([
      undefined,
      undefined,
    ]);
    expect(items[0].text()).toBe("Branch");

    const fallbackIcon = wrapper.get('[data-pc-section="nodeicon"]');
    expect(fallbackIcon.classes()).toEqual([]);

    wrapper.unmount();
  });

  it("applies tablist pass-through classes to PrimeVue scroll navigators", () => {
    const wrapper = mount(
      {
        components: { Tabs, TabList, Tab },
        template: `
          <Tabs value="0" scrollable>
            <TabList>
              <Tab v-for="i in 12" :key="i" :value="String(i - 1)">Tab {{ i }}</Tab>
            </TabList>
          </Tabs>
        `,
      },
      {
        global: {
          plugins: [[PrimeVue, { unstyled: true, pt: primeVuePassthrough }]],
        },
      },
    );

    const root = wrapper.get('[data-pc-name="tablist"]');
    expect(root.classes()).toContain("overflow-hidden");
    expect(wrapper.get('[data-pc-section="content"]').classes()).toContain(
      "overflow-x-auto",
    );
    expect(wrapper.get('[data-pc-section="tablist"]').classes()).toContain(
      "flex-nowrap",
    );
    wrapper.unmount();
  });

  it("keeps modal chrome bounded and scrollable", () => {
    expect(primeVuePassthrough.dialog.mask).toContain("pointer-events-auto");
    expect(primeVuePassthrough.dialog.mask).toContain("fixed");
    expect(primeVuePassthrough.dialog.mask).toContain("z-50");
    expect(primeVuePassthrough.confirmdialog.mask).toContain(
      "pointer-events-auto",
    );
    expect(primeVuePassthrough.dialog.root).toContain(
      "max-h-[calc(100dvh-2rem)]",
    );
    expect(primeVuePassthrough.dialog.root).toContain("flex-col");
    expect(primeVuePassthrough.dialog.header).toContain("shrink-0");
    expect(primeVuePassthrough.dialog.footer).toContain("shrink-0");
    expect(primeVuePassthrough.dialog.content.class).toContain("min-h-0");
    expect(primeVuePassthrough.dialog.content.class).toContain("overflow-auto");
    expect(primeVuePassthrough.dialog.content.tabindex).toBe("-1");
    expect(
      primeVuePassthrough.dialog.content["data-shell-dialog-content"],
    ).toBe("");
    const region = dialogScrollRegion("Shortcut list");
    expect(region).toMatchObject({
      class: primeVuePassthrough.dialog.content.class,
      tabindex: "0",
      role: "region",
      "aria-label": "Shortcut list",
      "data-shell-dialog-content": "",
    });
    expect(primeVuePassthrough.dialog.pcMaximizeButton.root).toContain(
      "rounded-md",
    );
    expect(primeVuePassthrough.dialog.pcCloseButton.root).toContain(
      "rounded-md",
    );
    expect(primeVuePassthrough.confirmdialog.content).toContain(
      "overflow-auto",
    );
  });

  it("animates modal masks in unstyled mode", () => {
    const mask = document.createElement("div");
    const root = document.createElement("div");
    mask.append(root);

    primeVuePassthrough.dialog.transition.onBeforeEnter(root);
    expect(mask.classList.contains("shell-dialog-mask-enter-active")).toBe(
      true,
    );
    expect(mask.classList.contains("shell-dialog-mask-leave-active")).toBe(
      false,
    );

    primeVuePassthrough.dialog.transition.onAfterEnter(root);
    expect(mask.classList.contains("shell-dialog-mask-enter-active")).toBe(
      false,
    );

    primeVuePassthrough.dialog.transition.onBeforeLeave(root);
    expect(mask.classList.contains("shell-dialog-mask-leave-active")).toBe(
      true,
    );
    expect(mask.classList.contains("shell-dialog-mask-enter-active")).toBe(
      false,
    );

    primeVuePassthrough.dialog.transition.onAfterLeave(root);
    expect(mask.classList.contains("shell-dialog-mask-leave-active")).toBe(
      false,
    );

    expect(primeVuePassthrough.dialog.transition.enterActiveClass).toBe(
      "shell-dialog-enter-active",
    );
    expect(primeVuePassthrough.dialog.transition.leaveActiveClass).toBe(
      "shell-dialog-leave-active",
    );
  });

  it("moves initial dialog focus from the header icon to the content region", () => {
    const root = document.createElement("div");
    const close = document.createElement("button");
    const content = document.createElement("div");
    close.setAttribute("data-pc-group-section", "headericon");
    content.setAttribute("data-shell-dialog-content", "");
    content.setAttribute("tabindex", "-1");
    root.append(close, content);
    document.body.append(root);

    close.focus();
    expect(document.activeElement).toBe(close);

    primeVuePassthrough.dialog.transition.onAfterEnter(root);
    expect(document.activeElement).toBe(content);

    root.remove();
  });

  it("opens a form dialog on its first field instead of the content region", () => {
    const root = document.createElement("div");
    const close = document.createElement("button");
    const content = document.createElement("div");
    close.setAttribute("data-pc-group-section", "headericon");
    content.setAttribute("data-shell-dialog-content", "");
    content.setAttribute("tabindex", "-1");
    content.innerHTML =
      '<button>Help</button><input type="hidden"><input id="name">';
    root.append(close, content);
    document.body.append(root);

    close.focus();
    primeVuePassthrough.dialog.transition.onAfterEnter(root);
    expect(document.activeElement?.id).toBe("name");

    root.remove();
  });

  it("styles drawers in unstyled mode", () => {
    expect(primeVuePassthrough.drawer.mask).toContain("pointer-events-auto");
    expect(primeVuePassthrough.drawer.mask).toContain("z-50");
    expect(primeVuePassthrough.drawer.root).toContain("fixed");
    expect(primeVuePassthrough.drawer.root).toContain("bg-surface-0");
    expect(primeVuePassthrough.drawer.content).toContain("min-h-0");
    expect(primeVuePassthrough.drawer.pcCloseButton.root).toContain(
      "rounded-full",
    );
  });

  it("names the autocomplete dropdown toggle", () => {
    const dropdown = primeVuePassthrough.autocomplete.dropdown;
    expect(dropdown({ props: { ariaLabel: "Namespace" } })["aria-label"]).toBe(
      "Show Namespace suggestions",
    );
    expect(dropdown({})["aria-label"]).toBe("Show suggestions");
    expect(
      dropdown({ props: { ariaLabelledby: "f-label", inputId: "f" } }),
    ).toMatchObject({
      id: "f-suggestions",
      "aria-label": "Show suggestions for",
      "aria-labelledby": "f-suggestions f-label",
    });
  });

  it("keeps the native file input out of the tab order and a11y tree", () => {
    expect(primeVuePassthrough.fileupload.input).toEqual({
      class: "sr-only",
      tabindex: "-1",
      "aria-hidden": "true",
    });
  });

  it("shows a focus ring on the keyboard-focusable table scroller", () => {
    expect(primeVuePassthrough.datatable.tableContainer).toContain(
      "focus-visible:ring-2",
    );
  });

  it("keeps data tables horizontally scrollable without stretching cells", () => {
    expect(primeVuePassthrough.datatable.tableContainer).toContain(
      "overflow-auto",
    );
    expect(primeVuePassthrough.datatable.tableContainer).toContain(
      "thin-scrollbar",
    );
    expect(primeVuePassthrough.datatable.table).toContain("w-max");
    expect(primeVuePassthrough.datatable.table).toContain("min-w-full");
  });

  it("allows constrained buttons to truncate their labels", () => {
    const root = primeVuePassthrough.button.root({
      props: {},
    } as Parameters<typeof primeVuePassthrough.button.root>[0]);

    expect(root).toContain("min-w-0");
    expect(primeVuePassthrough.button.label).toContain("min-w-0");
    expect(primeVuePassthrough.button.label).toContain("truncate");
  });

  it("styles PrimeVue tooltip directive overlays", () => {
    expect(primeVuePassthrough.directives.tooltip.root).toContain("absolute");
    expect(primeVuePassthrough.directives.tooltip.root).toContain("z-[1100]");
    expect(primeVuePassthrough.directives.tooltip.root).toContain("isolate");
    expect(primeVuePassthrough.directives.tooltip.text).toContain(
      "bg-surface-950",
    );
    expect(primeVuePassthrough.directives.tooltip.text).toContain("text-xs");
    expect(primeVuePassthrough.directives.tooltip.text).toContain("z-10");
    expect(primeVuePassthrough.directives.tooltip.arrow).toContain("rotate-45");
    expect(primeVuePassthrough.directives.tooltip.arrow).toContain("z-0");
  });

  it("styles autocomplete token mode before it is used by scope controls", () => {
    expect(primeVuePassthrough.autocomplete.inputMultiple).toContain("min-h-9");
    expect(primeVuePassthrough.autocomplete.inputMultiple).toContain(
      "focus-within:ring-2",
    );
    expect(primeVuePassthrough.autocomplete.inputChip).toContain("flex-1");
    expect(primeVuePassthrough.autocomplete.pcChip.root).toContain(
      "inline-flex",
    );
    expect(primeVuePassthrough.autocomplete.pcChip.label).toContain("truncate");
  });

  it("aligns and spins the loading indicator on scope-control inputs", () => {
    expect(primeVuePassthrough.select.loadingIcon).toContain("animate-spin");
    expect(primeVuePassthrough.multiselect.loadingIcon).toContain(
      "animate-spin",
    );
    expect(primeVuePassthrough.autocomplete.loader).toContain("absolute");
    expect(primeVuePassthrough.autocomplete.loader).toContain("animate-spin");
    expect(primeVuePassthrough.autocomplete.loader).toContain(
      "-translate-y-1/2",
    );
    expect(primeVuePassthrough.autocomplete.loader).toContain(
      "data-[p-has-dropdown=true]:right-8",
    );
  });

  it("renders the select loading icon via the pass-through key", () => {
    const wrapper = mount(Select, {
      props: { loading: true, options: [] },
      global: {
        plugins: [[PrimeVue, { unstyled: true, pt: primeVuePassthrough }]],
      },
    });
    const icon = wrapper.find('[data-pc-section="loadingicon"]');
    expect(icon.exists()).toBe(true);
    expect(icon.classes()).toContain("animate-spin");
    wrapper.unmount();
  });

  it("keeps searchable select filter icons anchored inside the filter field", () => {
    expect(primeVuePassthrough.select.overlay).toContain("p-0");
    expect(primeVuePassthrough.select.header).toContain("border-b");
    expect(primeVuePassthrough.select.pcFilterContainer.root).toContain(
      "relative",
    );
    expect(primeVuePassthrough.select.pcFilterContainer.root).toContain(
      "items-center",
    );
    expect(primeVuePassthrough.select.pcFilter.root).toContain("pl-9");
    expect(primeVuePassthrough.select.pcFilterIconContainer.root).toContain(
      "absolute",
    );
    expect(primeVuePassthrough.select.pcFilterIconContainer.root).toContain(
      "inset-y-0",
    );
    expect(primeVuePassthrough.select.pcFilterIconContainer.root).toContain(
      "items-center",
    );
    expect(primeVuePassthrough.multiselect.pcFilterContainer.root).toContain(
      "relative",
    );
    expect(primeVuePassthrough.multiselect.pcFilterContainer.root).toContain(
      "flex-1",
    );
  });

  it("merges conflicting button classes so size props take effect", () => {
    const small = primeVuePassthrough.button.root({
      props: { size: "small" },
    } as Parameters<typeof primeVuePassthrough.button.root>[0]);
    expect(small).toContain("text-xs");
    expect(small).toContain("px-2.5");
    expect(small).not.toContain("text-sm");
    expect(small).not.toContain("px-3");

    const iconOnly = primeVuePassthrough.button.root({
      props: { size: "small" },
      instance: { hasIcon: true },
    } as Parameters<typeof primeVuePassthrough.button.root>[0]);
    // An icon-only button is squared by symmetric padding, not text padding.
    expect(iconOnly).toContain("p-1.5");
    expect(iconOnly).not.toContain("px-2.5");

    const large = primeVuePassthrough.button.root({
      props: { size: "large" },
    } as Parameters<typeof primeVuePassthrough.button.root>[0]);
    expect(large).toContain("text-base");
    expect(large).toContain("px-4");
    expect(large).toContain("py-2");
    expect(large).not.toContain("text-sm");

    const rounded = primeVuePassthrough.button.root({
      props: { rounded: true },
    } as Parameters<typeof primeVuePassthrough.button.root>[0]);
    expect(rounded).toContain("rounded-full");
    expect(rounded).not.toContain("rounded-md");
  });

  it("keeps popup ARIA off password inputs without a strength overlay", () => {
    const wrapper = mount(Password, {
      props: { feedback: false, inputId: "pw" },
    });
    const input = wrapper.find("input#pw");
    expect(input.attributes("aria-expanded")).toBeUndefined();
    expect(input.attributes("aria-haspopup")).toBeUndefined();
    expect(input.classes()).toContain("pr-9");

    const withMeter = mount(Password, { props: { inputId: "pw2" } });
    expect(withMeter.find("input#pw2").attributes("aria-expanded")).toBe(
      "false",
    );
  });

  it("makes the password reveal toggle a keyboard button that keeps focus", async () => {
    const wrapper = mount(Password, {
      props: { feedback: false, toggleMask: true, inputId: "pw3" },
      attachTo: document.body,
    });
    const show = wrapper.get('[data-pc-section="unmaskicon"]');
    expect(show.attributes("role")).toBe("button");
    expect(show.attributes("tabindex")).toBe("0");
    expect(show.attributes("aria-label")).toBe("Show password");
    expect(show.attributes("aria-hidden")).toBe("false");

    await show.trigger("keydown", { key: "Enter" });
    await new Promise((r) => requestAnimationFrame(() => r(null)));
    expect(wrapper.find("input#pw3").attributes("type")).toBe("text");
    const hide = wrapper.get('[data-pc-section="maskicon"]');
    expect(hide.attributes("aria-label")).toBe("Hide password");
    expect(document.activeElement).toBe(hide.element);
    wrapper.unmount();
  });

  it("keeps aria-level off menu items and names them by their content", async () => {
    const model = [{ label: "Open" }, { label: "Rename" }];
    const tiered = mount(TieredMenu, { props: { model } });
    const tieredItems = tiered.findAll('[role="menuitem"]');
    expect(tieredItems).toHaveLength(2);
    for (const item of tieredItems) {
      expect(item.attributes("aria-level")).toBeUndefined();
      // A shown shortcut is then part of the name, as WCAG 2.5.3 needs.
      expect(item.attributes("aria-label")).toBeUndefined();
    }
    tiered.unmount();

    const context = mount(ContextMenu, {
      props: { model },
      attachTo: document.body,
    });
    (context.vm as unknown as { show: (e: MouseEvent) => void }).show(
      new MouseEvent("contextmenu", { clientX: 10, clientY: 10 }),
    );
    await nextTick();
    const items = document.querySelectorAll('[role="menuitem"]');
    expect(items).toHaveLength(2);
    for (const item of items)
      expect(item.hasAttribute("aria-level")).toBe(false);
    context.unmount();
  });

  it("draws unchecked checkbox and radio borders that clear 3:1 on the dark surface", () => {
    for (const box of [
      String(primeVuePassthrough.checkbox.box),
      String(primeVuePassthrough.radiobutton.box),
    ]) {
      expect(box).toContain("dark:border-surface-500");
      expect(box).not.toContain("dark:border-surface-600");
    }
  });

  it("keeps a filtered Select's focus sentinels visible to assistive tech", async () => {
    const wrapper = mount(Select, {
      attachTo: document.body,
      props: {
        options: ["a", "b"],
        filter: true,
        appendTo: "self",
        modelValue: null,
      },
    });
    await wrapper.find('[data-pc-section="dropdown"]').trigger("click");
    await new Promise((r) => setTimeout(r, 0));
    const sentinels = document.querySelectorAll(
      '[data-p-hidden-focusable="true"]',
    );
    expect(sentinels.length).toBeGreaterThan(0);
    for (const el of sentinels) {
      expect(el.getAttribute("aria-hidden")).toBeNull();
      expect(el.getAttribute("tabindex")).toBe("0");
    }
    wrapper.unmount();
  });

  it("names a Select option by what it shows, not by its label alone", async () => {
    const wrapper = mount(Select, {
      attachTo: document.body,
      props: {
        options: [{ label: "db", kind: "Postgres" }],
        optionLabel: "label",
        appendTo: "self",
        modelValue: null,
      },
      slots: {
        option: `<template #option="{ option }">{{ option.label }} {{ option.kind }}</template>`,
      },
    });
    await wrapper.find('[data-pc-section="dropdown"]').trigger("click");
    await new Promise((r) => setTimeout(r, 0));
    const item = document.querySelector('[role="option"]')!;
    expect(item.getAttribute("aria-label")).toBeNull();
    expect(item.textContent).toContain("db Postgres");
    wrapper.unmount();
  });

  it("names an AutoComplete option by what it shows, not by its label alone", async () => {
    const wrapper = mount(AutoComplete, {
      attachTo: document.body,
      props: {
        suggestions: [],
        optionLabel: "label",
        dropdown: true,
        appendTo: "self",
        modelValue: null,
      },
      slots: {
        option: `<template #option="{ option }">{{ option.label }} {{ option.kind }}</template>`,
      },
    });
    await wrapper.find('[data-pc-section="dropdown"]').trigger("click");
    await wrapper.setProps({
      suggestions: [{ label: "web", kind: "Container" }],
    });
    await new Promise((r) => setTimeout(r, 0));
    const item = document.querySelector('[role="option"]')!;
    expect(item.getAttribute("aria-label")).toBeNull();
    expect(item.textContent).toContain("web Container");
    wrapper.unmount();
  });

  it("keeps a MultiSelect option's checkbox out of focus and the accessibility tree", async () => {
    const wrapper = mount(MultiSelect, {
      attachTo: document.body,
      props: {
        options: [{ label: "Name", value: "name" }],
        optionLabel: "label",
        optionValue: "value",
        appendTo: "self",
        modelValue: [],
      },
    });
    await wrapper.find('[data-pc-section="dropdown"]').trigger("click");
    await new Promise((r) => setTimeout(r, 0));
    const item = document.querySelector('[role="option"]')!;
    expect(item.getAttribute("aria-label")).toBeNull();
    expect(item.textContent?.trim()).toBe("Name");
    const box = item.querySelector('[data-pc-name="pcoptioncheckbox"]')!;
    expect(box.hasAttribute("inert")).toBe(true);
    wrapper.unmount();
  });
});
