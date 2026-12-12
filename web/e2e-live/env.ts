import { readFileSync } from "node:fs";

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

function port(key: string, fallback: number): number {
  return Number(process.env[key] ?? fallback);
}

export const live = {
  admin: {
    username: value("SHELLCN_BOOTSTRAP_ADMIN_USERNAME", "admin"),
    password: value("SHELLCN_BOOTSTRAP_ADMIN_PASSWORD"),
  },
  targets: {
    ssh: {
      host: "127.0.0.1",
      port: port("LIVE_SSH_PORT", 22222),
      user: "tester",
      password: "tester-pass",
    },
    postgres: {
      host: "127.0.0.1",
      port: port("LIVE_PG_PORT", 55432),
      user: "postgres",
      password: "pg-pass",
      database: "shop",
    },
    mysql: {
      host: "127.0.0.1",
      port: port("LIVE_MYSQL_PORT", 53306),
      user: "root",
      password: "my-pass",
      database: "shop",
    },
  },
};
