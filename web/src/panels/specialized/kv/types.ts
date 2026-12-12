import type { KVKeyRef } from "../kvValue";

export interface KVEntry extends KVKeyRef {
  type?: string;
  ttl?: number;
  size?: number;
  value?: unknown;
}

export interface KVDetail extends KVEntry {
  encoding?: string;
  valueEncoding?: string;
  truncated?: boolean;
  readOnly?: string;
}

export interface KVLeaf {
  label: string;
  entry: KVEntry;
}

export interface KVFolder {
  id: string;
  label: string;
  prefix: string;
  count: number;
  folders: KVFolder[];
  leaves: KVLeaf[];
}

export interface KVRow {
  id: string;
  label: string;
  depth: number;
  folder?: KVFolder;
  entry?: KVEntry;
}

export interface KVNewKey {
  key: string;
  type: string;
  value: string;
}

export interface KVMember {
  member: string;
  memberEncoding?: string;
  value?: string;
  valueEncoding?: string;
  score?: number;
  index?: number;
}

export interface KVMemberPage {
  type: string;
  total: number;
  items: KVMember[];
  cursor?: string;
}
