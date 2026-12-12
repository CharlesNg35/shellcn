<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import { useClipboard } from "@vueuse/core";
import AppAlert from "@/components/AppAlert.vue";
import AppIcon from "@/components/AppIcon.vue";
import type { TrustChallenge } from "@/api/connectionSession";

const props = defineProps<{
  challenge: TrustChallenge;
  trusting?: boolean;
  canTrust?: boolean;
}>();
const emit = defineEmits<{ trust: [value: string] }>();

const { copy, copied } = useClipboard({ legacy: true });

const title = computed(() =>
  props.challenge.mismatch
    ? `The server ${props.challenge.kind} changed`
    : `Verify the server ${props.challenge.kind}`,
);

const details = computed(() =>
  [
    { label: "Subject", value: props.challenge.subject },
    { label: "Issuer", value: props.challenge.issuer },
    {
      label: "Expires",
      value: props.challenge.notAfter
        ? new Date(props.challenge.notAfter).toLocaleString()
        : "",
    },
  ].filter((row) => row.value),
);
</script>

<template>
  <AppAlert
    :tone="challenge.mismatch ? 'danger' : 'warning'"
    :title="title"
    class="w-full text-left"
    data-testid="trust-challenge"
  >
    <div class="space-y-3">
      <p v-if="challenge.mismatch">
        The fingerprint no longer matches the pinned one. This happens when the
        certificate was renewed, or when someone is intercepting the
        connection. Only trust it after confirming the change with the server
        owner.
      </p>
      <p v-else>
        This server is not trusted yet. Compare the fingerprint below with the
        one shown on the server, then trust it to pin it for this connection.
      </p>
      <div>
        <div class="mb-1 flex items-center justify-between gap-2">
          <span class="text-xs font-medium tracking-wide uppercase opacity-80">
            SHA-256 fingerprint
          </span>
          <Button
            size="small"
            variant="text"
            :aria-label="copied ? 'Fingerprint copied' : 'Copy fingerprint'"
            @click="copy(challenge.value)"
          >
            <AppIcon
              :icon="{ type: 'lucide', value: copied ? 'check' : 'copy' }"
              :size="14"
            />
          </Button>
        </div>
        <code
          class="block rounded-md bg-surface-0/60 p-2 font-mono text-xs break-all text-surface-900 select-all dark:bg-surface-950/60 dark:text-surface-50"
          data-testid="trust-fingerprint"
          >{{ challenge.value }}</code
        >
      </div>
      <dl
        v-if="details.length"
        class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs"
      >
        <template v-for="row in details" :key="row.label">
          <dt class="font-medium opacity-80">{{ row.label }}</dt>
          <dd class="break-all">{{ row.value }}</dd>
        </template>
      </dl>
      <p v-if="challenge.description" class="text-xs opacity-80">
        {{ challenge.description }}
      </p>
      <div class="flex justify-end">
        <Button
          v-if="canTrust"
          size="small"
          :severity="challenge.mismatch ? 'danger' : undefined"
          :loading="trusting"
          :label="
            challenge.mismatch
              ? 'Trust new certificate and connect'
              : 'Trust and connect'
          "
          @click="emit('trust', challenge.value)"
        />
        <span v-else class="text-xs opacity-80">
          Ask the connection owner to trust this {{ challenge.kind }}.
        </span>
      </div>
    </div>
  </AppAlert>
</template>
