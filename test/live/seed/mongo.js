const shop = db.getSiblingDB("shop");

const regions = ["eu-west", "us-east", "ap-south", "sa-east"];
const customers = [];
for (let i = 1; i <= 5000; i++) {
  customers.push({
    _id: i,
    name: `Customer ${i}`,
    email: `customer${i}@example.test`,
    region: regions[i % regions.length],
    vip: i % 17 === 0,
    balance: NumberDecimal(`${i}.${String(i % 100).padStart(2, "0")}`),
    lifetimeOrders: NumberLong(i * 1000003),
    createdAt: new Date(Date.UTC(2024, i % 12, (i % 28) + 1, i % 24)),
    address: {
      street: `${i} Main Street`,
      city: i % 2 ? "Zürich" : "東京",
      geo: { lat: 47.37 + i / 1e5, lng: 8.54 - i / 1e5 },
    },
    tags: i % 3 ? ["retail", "newsletter"] : [],
    notes: i % 50 === 0 ? null : "regular",
  });
}
shop.customers.insertMany(customers);
shop.customers.createIndex({ email: 1 }, { unique: true });
shop.customers.createIndex({ region: 1, createdAt: -1 });

shop.types.insertMany([
  { _id: "int64", value: NumberLong("9223372036854775807") },
  { _id: "int32", value: NumberInt(2147483647) },
  { _id: "decimal128", value: NumberDecimal("12345678901234567890.123456789") },
  { _id: "double", value: 3.141592653589793 },
  { _id: "date", value: ISODate("2024-02-29T12:34:56.789Z") },
  { _id: "binary", value: BinData(0, "AAEC/f7/") },
  { _id: "uuid", value: UUID("3b241101-e2bb-4255-8caf-4136c566a962") },
  { _id: "objectId", value: ObjectId("65a1b2c3d4e5f60718293a4b") },
  { _id: "regex", value: /^live.*seed$/i },
  { _id: "timestamp", value: Timestamp({ t: 1700000000, i: 1 }) },
  { _id: "minKey", value: MinKey() },
  { _id: "maxKey", value: MaxKey() },
  { _id: "null", value: null },
  { _id: "bool", value: true },
  { _id: "unicode", value: "héllo wörld 你好 🚀" },
  {
    _id: "deep",
    value: { a: { b: { c: { d: { e: { f: { g: "deepest" } } } } } } },
  },
  { _id: "array", value: [1, "two", { three: 3 }, [4, [5]]] },
  { _id: "bigString", value: "x".repeat(200000) },
]);

const orders = [];
for (let i = 1; i <= 20000; i++) {
  orders.push({
    customerId: (i % 5000) + 1,
    total: NumberDecimal(`${(i % 997) + 1}.99`),
    items: [
      { sku: `SKU-${i % 100}`, qty: NumberInt((i % 5) + 1) },
      { sku: `SKU-${(i + 7) % 100}`, qty: NumberInt(1) },
    ],
    placedAt: new Date(Date.UTC(2025, i % 12, (i % 28) + 1)),
  });
}
shop.orders.insertMany(orders);

shop.createCollection("empty_collection");
shop.createView("vip_customers", "customers", [{ $match: { vip: true } }]);

db.getSiblingDB("analytics").events.insertOne({ kind: "seed", at: new Date() });
shop.edge_types.insertMany([
  {
    _id: 1,
    big: NumberLong("9007199254740993"),
    small: NumberLong("7"),
    ratio: Double(5),
    count: NumberInt(3),
    price: NumberDecimal("12345678901234567890.0123456789"),
    at: ISODate("2026-03-29T01:30:00Z"),
    ref: ObjectId("64b7f0c2a1b2c3d4e5f60718"),
    uid: UUID("a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11"),
    flag: null,
    label: "  leading and trailing  ",
    nested: { arr: [1, NumberLong("2"), { deep: 1.5 }] },
  },
  {
    _id: ObjectId("64b7f0c2a1b2c3d4e5f60719"),
    label: "héllo wörld — 日本語 — 🚀🔥 — مرحبا",
    ref: "shadow",
  },
]);

shop.live_seed_done.insertOne({ done: true });
