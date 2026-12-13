<script setup lang="ts">
import { ref } from "vue";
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
function showAt(event: Event): void {
  popupMenu.value?.hide();
  contextMenu.value?.show(event);
}
function toggleAt(event: Event): void {
  contextMenu.value?.hide();
  popupMenu.value?.toggle(event);
}
function openAt(anchor: HTMLElement): void {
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
    @hide="emit('hide')"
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
