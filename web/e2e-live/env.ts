import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { liveSlot } from "./slotEnv";

function readEnvFile(path: string | undefined): Record<string, string> {
  if (!path) return {};
  return Object.fromEntries(
    readFileSync(path, "utf8")
      .split("\n")
      .filter((line) => line.includes("="))
      .map((line) => {
        const at = line.indexOf("=");
        return [line.slice(0, at), line.slice(at + 1)];
      }),
  );
}

const file = readEnvFile(process.env.LIVE_ENV_FILE);

function value(key: string, fallback?: string): string {
  const v = process.env[key] ?? file[key] ?? fallback;
  if (v === undefined) throw new Error(`live e2e: ${key} is not set`);
  return v;
}

const slot = liveSlot(process.env.LIVE_SLOT ?? file.LIVE_SLOT);
const base = 20000 + slot * 100;

function port(key: string, offset: number): number {
  return Number(process.env[key] ?? base + offset);
}

const host = "127.0.0.1";
const root =
  process.env.LIVE_ROOT ?? fileURLToPath(new URL("../..", import.meta.url));
const stateDir =
  process.env.LIVE_STATE_DIR ?? resolve(root, `tmp/live/slot-${slot}`);

export const live = {
  slot,
  root,
  stateDir,
  serverPort: port("LIVE_SERVER_PORT", 81),
  metricsPort: port("LIVE_METRICS_PORT", 83),
  composeProject: `shellcn-live-${slot}`,
  admin: {
    username: value("SHELLCN_BOOTSTRAP_ADMIN_USERNAME", "admin"),
    password: value("SHELLCN_BOOTSTRAP_ADMIN_PASSWORD"),
  },
  targets: {
    ssh: {
      host,
      port: port("LIVE_SSH_PORT", 22),
      user: "tester",
      password: "tester-pass",
    },
    postgres: {
      host,
      port: port("LIVE_PG_PORT", 32),
      user: "postgres",
      password: "pg-pass",
      database: "shop",
    },
    mysql: {
      host,
      port: port("LIVE_MYSQL_PORT", 33),
      user: "root",
      password: "my-pass",
      database: "shop",
    },
    mongo: {
      host,
      port: port("LIVE_MONGO_PORT", 17),
      user: "root",
      password: "mongo-pass",
      database: "shop",
    },
    redis: { host, port: port("LIVE_REDIS_PORT", 79) },
    sftp: {
      host,
      port: port("LIVE_SFTP_PORT", 23),
      user: "tester",
      password: "tester-pass",
    },
    ftp: {
      host,
      port: port("LIVE_FTP_PORT", 21),
      passive: [port("LIVE_FTP_PASV_MIN", 50), port("LIVE_FTP_PASV_MAX", 54)],
      user: "tester",
      password: "tester-pass",
    },
    ftps: {
      host,
      port: port("LIVE_FTPS_PORT", 24),
      passive: [port("LIVE_FTPS_PASV_MIN", 60), port("LIVE_FTPS_PASV_MAX", 64)],
      user: "tester",
      password: "tester-pass",
    },
    smb: {
      host,
      port: port("LIVE_SMB_PORT", 45),
      share: "data",
      user: "tester",
      password: "tester-pass",
    },
    s3: {
      endpoint: `http://${host}:${port("LIVE_S3_PORT", 90)}`,
      bucket: "live-bucket",
      accessKey: "live-access-key",
      secretKey: "live-secret-key",
    },
    webdav: {
      url: `http://${host}:${port("LIVE_WEBDAV_PORT", 91)}/`,
      user: "tester",
      password: "tester-pass",
    },
    vnc: { host, port: port("LIVE_VNC_PORT", 59), password: "vnc-pass" },
    rdp: {
      host,
      port: port("LIVE_RDP_PORT", 89),
      user: "tester",
      password: "tester-pass",
    },
    rdpNla: {
      host,
      port: port("LIVE_RDP_NLA_PORT", 88),
      user: "tester",
      password: "tester-pass",
    },
    k8s: { port: port("LIVE_K8S_PORT", 43) },
    pve: { host, port: port("LIVE_PVE_PORT", 6) },
    ldap: {
      host,
      port: port("LIVE_LDAP_PORT", 38),
      baseDn: "dc=live,dc=test",
      bindDn: "cn=admin,dc=live,dc=test",
      password: "ldap-pass",
    },
  },
};

export type LiveTargets = typeof live.targets;
