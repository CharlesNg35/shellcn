<script setup lang="ts">
import { nextTick, ref } from "vue";
import ContextMenu from "primevue/contextmenu";
import TieredMenu from "primevue/tieredmenu";
import type { MenuItem } from "primevue/menuitem";
import ActionConfirmDialog from "./ActionConfirmDialog.vue";
import MenuItemContent from "./MenuItemContent.vue";
import type { ResourceContextMenu } from "./useResourceContextMenu";

const props = defineProps<{
  connectionId: string;
  menu: ResourceContextMenu;
  model: MenuItem[];
}>();
const emit = defineEmits<{ hide: [] }>();

const contextMenu = ref<InstanceType<typeof ContextMenu> | null>(null);
const popupMenu = ref<InstanceType<typeof TieredMenu> | null>(null);

// showAt opens the menu at the pointer (right-click); toggleAt anchors it to
// the clicked control (a row's ⋮ button); openAt anchors it to an element and
// moves focus into it (the menu key on a focused cell).
// A menu opened from the keyboard hands focus back to its anchor when it
// closes without moving focus elsewhere (Escape, or an item opening nothing).
let restoreTo: HTMLElement | null = null;

function showAt(event: Event): void {
  restoreTo = null;
  popupMenu.value?.hide();
  contextMenu.value?.show(event);
}
function toggleAt(event: Event): void {
  restoreTo = null;
  contextMenu.value?.hide();
  popupMenu.value?.toggle(event);
}
function openAt(anchor: HTMLElement): void {
  restoreTo = anchor;
  contextMenu.value?.hide();
  const menu = popupMenu.value as unknown as {
    show: (event: Event, focus?: boolean) => void;
  } | null;
  menu?.show({ currentTarget: anchor } as unknown as Event, true);
}
function hide(): void {
  contextMenu.value?.hide();
  popupMenu.value?.hide();
}

function onPopupHide(): void {
  emit("hide");
  const target = restoreTo;
  restoreTo = null;
  if (!target) return;
  void nextTick(() => {
    const active = document.activeElement;
    const lost =
      !active ||
      active === document.body ||
      active.closest(
        '[data-pc-name="tieredmenu"], [data-pc-name="contextmenu"]',
      );
    if (lost && target.isConnected) target.focus();
  });
}

defineExpose({ showAt, toggleAt, openAt, hide });

const runner = props.menu.runner;
</script>

<template>
  <ContextMenu
    ref="contextMenu"
    :model="model"
    data-test="grid-context-menu"
    @hide="emit('hide')"
  >
    <template #item="{ item, props: ip, hasSubmenu }">
      <MenuItemContent
        :item="item"
        :action="ip.action"
        :has-submenu="hasSubmenu"
      />
    </template>
  </ContextMenu>
  <TieredMenu
    ref="popupMenu"
    :model="model"
    popup
    data-test="grid-row-menu"
    @hide="onPopupHide"
  >
    <template #item="{ item, props: ip, hasSubmenu }">
      <MenuItemContent
        :item="item"
        :action="ip.action"
        :has-submenu="hasSubmenu"
      />
    </template>
  </TieredMenu>
  <ActionConfirmDialog
    :ref="runner.bindDialog"
    :action="runner.pending.value"
    :busy="runner.busy.value"
    :error="runner.error.value"
    :connection-id="connectionId"
    :resource="runner.first.value.resource"
    :record="runner.first.value.record"
    :target-count="runner.targets.value.length"
    :view="runner.view.value"
    @submit="runner.submit"
    @input="runner.setInput"
    @cancel="runner.cancel"
  />
</template>
