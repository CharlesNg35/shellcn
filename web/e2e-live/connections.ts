import type { Page } from "@playwright/test";
import type { AgentHost } from "./agent";
import { docker, targetContainer } from "./docker";
import { live } from "./env";
import { createConnection, uniqueName, type FieldValue } from "./fixtures";
import {
  optionLabel,
  pluginManifest,
  probeValue,
  type PluginManifest,
} from "./manifest";

type Fields = (m: PluginManifest) => Record<string, FieldValue>;

interface ConnectionSpec {
  plugin: string;
  fields: Fields;
  agent?: AgentHost;
}

const t = live.targets;

function option(m: PluginManifest, key: string, value: unknown): FieldValue {
  return { select: optionLabel(m, key, value) };
}

function kubeconfig(): string {
  return docker(
    "exec",
    targetContainer("k3s"),
    "cat",
    "/etc/rancher/k3s/k3s.yaml",
  ).replace(
    /server: https:\/\/[^\s]+/,
    `server: https://127.0.0.1:${t.k8s.port}`,
  );
}

const sshFields =
  (target: typeof t.ssh): Fields =>
  (m) => ({
    host: target.host,
    port: target.port,
    user: target.user,
    password: target.password,
    host_key: probeValue(m, "host_key"),
  });

export const connectionSpecs = {
  ssh: { plugin: "ssh", fields: sshFields(t.ssh) },
  sftp: { plugin: "sftp", fields: sshFields(t.sftp) },
  ftp: {
    plugin: "ftp",
    fields: () => ({
      host: t.ftp.host,
      port: t.ftp.port,
      passive_port_start: t.ftp.passive[0],
      passive_port_end: t.ftp.passive[1],
      username: t.ftp.user,
      password: t.ftp.password,
    }),
  },
  ftps: {
    plugin: "ftps",
    fields: (m) => ({
      host: t.ftps.host,
      port: t.ftps.port,
      passive_port_start: t.ftps.passive[0],
      passive_port_end: t.ftps.passive[1],
      tls_mode: option(m, "tls_mode", "explicit"),
      verify_tls: { toggle: false },
      username: t.ftps.user,
      password: t.ftps.password,
    }),
  },
  webdav: {
    plugin: "webdav",
    fields: () => ({
      url: t.webdav.url,
      username: t.webdav.user,
      password: t.webdav.password,
    }),
  },
  smb: {
    plugin: "smb",
    fields: () => ({
      host: t.smb.host,
      port: t.smb.port,
      share: t.smb.share,
      username: t.smb.user,
      password: t.smb.password,
    }),
  },
  s3: {
    plugin: "s3",
    fields: () => ({
      bucket: t.s3.bucket,
      endpoint: t.s3.endpoint,
      path_style: { toggle: true },
      access_key_id: t.s3.accessKey,
      secret_access_key: t.s3.secretKey,
    }),
  },
  docker: { plugin: "docker", fields: () => ({}), agent: "docker" },
  swarm: { plugin: "swarm", fields: () => ({}), agent: "docker" },
  podman: { plugin: "podman", fields: () => ({}), agent: "podman" },
  server_monitor: {
    plugin: "server_monitor",
    fields: () => ({}),
    agent: "host",
  },
  vnc: {
    plugin: "vnc",
    fields: () => ({
      host: t.vnc.host,
      port: t.vnc.port,
      password: t.vnc.password,
    }),
  },
  rdp: {
    plugin: "rdp",
    fields: (m) => ({
      host: t.rdp.host,
      port: t.rdp.port,
      username: t.rdp.user,
      password: t.rdp.password,
      tls_verification: option(m, "tls_verification", "insecure"),
    }),
  },
  rdpTuned: {
    plugin: "rdp",
    fields: (m) => ({
      host: t.rdp.host,
      port: t.rdp.port,
      username: t.rdp.user,
      password: t.rdp.password,
      tls_verification: option(m, "tls_verification", "insecure"),
      connection_speed: option(m, "connection_speed", "low"),
      keyboard_layout: option(m, "keyboard_layout", "fr-fr"),
    }),
  },
  rdpStartProgram: {
    plugin: "rdp",
    fields: (m) => ({
      host: t.rdp.host,
      port: t.rdp.port,
      username: t.rdp.user,
      password: t.rdp.password,
      tls_verification: option(m, "tls_verification", "insecure"),
      start_program: "/usr/local/bin/live-start-program",
    }),
  },
  rdpPinned: {
    plugin: "rdp",
    fields: () => ({
      host: t.rdp.host,
      port: t.rdp.port,
      username: t.rdp.user,
      password: t.rdp.password,
    }),
  },
  rdpNla: {
    plugin: "rdp",
    fields: (m) => ({
      host: t.rdpNla.host,
      port: t.rdpNla.port,
      username: t.rdpNla.user,
      password: t.rdpNla.password,
      tls_verification: option(m, "tls_verification", "insecure"),
    }),
  },
  rdpNlaWrongPassword: {
    plugin: "rdp",
    fields: (m) => ({
      host: t.rdpNla.host,
      port: t.rdpNla.port,
      username: t.rdpNla.user,
      password: "not-the-password",
      tls_verification: option(m, "tls_verification", "insecure"),
    }),
  },
  kubernetes: {
    plugin: "kubernetes",
    fields: () => ({ kubeconfig: kubeconfig() }),
  },
  postgresql: {
    plugin: "postgresql",
    fields: () => ({
      host: t.postgres.host,
      port: t.postgres.port,
      database: t.postgres.database,
      username: t.postgres.user,
      password: t.postgres.password,
    }),
  },
  mysql: {
    plugin: "mysql",
    fields: () => ({
      host: t.mysql.host,
      port: t.mysql.port,
      database: t.mysql.database,
      username: t.mysql.user,
      password: t.mysql.password,
    }),
  },
  "postgresql-writable": {
    plugin: "postgresql",
    fields: () => ({
      host: t.postgres.host,
      port: t.postgres.port,
      database: t.postgres.database,
      username: t.postgres.user,
      password: t.postgres.password,
      read_only: { toggle: false },
    }),
  },
  "mysql-writable": {
    plugin: "mysql",
    fields: () => ({
      host: t.mysql.host,
      port: t.mysql.port,
      database: t.mysql.database,
      username: t.mysql.user,
      password: t.mysql.password,
      read_only: { toggle: false },
    }),
  },
  redis: {
    plugin: "redis",
    fields: () => ({ host: t.redis.host, port: t.redis.port }),
  },
  mongodb: {
    plugin: "mongodb",
    fields: (m) => ({
      host: t.mongo.host,
      port: t.mongo.port,
      database: t.mongo.database,
      auth: option(m, "auth", "password"),
      username: t.mongo.user,
      password: t.mongo.password,
    }),
  },
  proxmox: {
    plugin: "proxmox",
    fields: (m) => ({
      host: t.pve.host,
      port: t.pve.port,
      verify_tls: { toggle: false },
      auth: option(m, "auth", "token"),
      token_id: "root@pam!shellcn",
      token_secret: "fake-token-secret",
    }),
  },
  ldap: {
    plugin: "ldap",
    fields: (m) => ({
      host: t.ldap.host,
      port: t.ldap.port,
      base_dn: t.ldap.baseDn,
      auth: option(m, "auth", "simple"),
      bind_dn: t.ldap.bindDn,
      password: t.ldap.password,
      read_only: { toggle: false },
    }),
  },
} satisfies Record<string, ConnectionSpec>;

export type LiveProtocol = keyof typeof connectionSpecs;

export interface LiveConnection {
  name: string;
  plugin: string;
  title: string;
  agent?: AgentHost;
}

// Creates a connection through the real "Add connection" form; labels and
// option text come from the plugin's served manifest.
export async function createLiveConnection(
  page: Page,
  protocol: LiveProtocol,
  extra: Record<string, FieldValue> = {},
): Promise<LiveConnection> {
  const spec: ConnectionSpec = connectionSpecs[protocol];
  const manifest = await pluginManifest(page.request, spec.plugin);
  const name = uniqueName(`live-${protocol}`);
  await createConnection(page, manifest.title, name, {
    ...spec.fields(manifest),
    ...extra,
  });
  return {
    name,
    plugin: spec.plugin,
    title: manifest.title,
    agent: spec.agent,
  };
}
