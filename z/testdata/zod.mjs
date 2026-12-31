// Generates zod.json, the results of the real Zod for the schemas in
// conformance_test.go. To update it:
//
//	npm install --no-save zod@4.6.7 && node zod.mjs > zod.json
import * as z from "zod";

const user = z.strictObject({
  name: z.string("Name must be text").min(2, "Name is too short").max(5),
  email: z.email(),
  age: z.int().min(18).optional(),
  role: z.enum(["admin", "member"]).default("member"),
  note: z.string().nullable(),
});
const node = z.strictObject({ name: z.string(), get children() { return z.array(node); } });

const cases = {
  string: [z.string(), ['"x"', "1", "null", "true", "{}", "[]", '""', '"a\\n\\u00e9\\"\\\\"']],
  stringMsg: [z.string("Not text"), ["1"]],
  min: [z.string().min(2), ['"a"', '"ab"', '"😀"', '"é😀"']],
  max: [z.string().max(1), ['"ab"', '"😀"', '"é"']],
  length: [z.string().length(2), ['"a"', '"ab"', '"abc"']],
  manyChecks: [z.string("S").min(5).regex(/^z/, "M").endsWith("q"), ['"abc"', "1"]],
  regex: [z.string().regex(/^a+$/), ['"b"', '"aa"']],
  starts: [z.string().startsWith("ab"), ['"b"', '"abc"']],
  ends: [z.string().endsWith("ab"), ['"b"', '"cab"']],
  includes: [z.string().includes("ab"), ['"b"', '"cabc"']],
  trim: [z.string().trim().min(1), ['"  "', '" a "', '"\\u00a0a"']],
  lower: [z.string().toLowerCase(), ['"ABé"', '"ÀÉ"']],
  upper: [z.string().toUpperCase().max(2), ['"ab"', '"abc"']],
  email: [z.email(), ['"a@b.co"', '"a.b+c@x-y.example.com"', '"a@b"', '"a..b@c.de"', '".a@b.co"', '"a.@b.co"', '"A <a@b.co>"', '"a@b.co\\n"', '""']],
  uuid: [z.uuid(), ['"123e4567-e89b-12d3-a456-426614174000"', '"00000000-0000-0000-0000-000000000000"', '"123e4567-e89b-02d3-a456-426614174000"', '"123E4567-E89B-12D3-A456-426614174000"', '"x"']],
  url: [z.url(), ['"https://a.b/c?d=e#f"', '"mailto:a@b.co"', '"/a"', '"a.b"', '"http://"', '" http://a "', '"https://x y"']],
  date: [z.iso.date(), ['"2024-02-29"', '"2023-02-29"', '"2000-02-29"', '"1900-02-29"', '"2024-13-01"', '"2024-1-1"']],
  time: [z.iso.time(), ['"10:20"', '"10:20:30"', '"10:20:30.123"', '"24:00"', '"10:20Z"']],
  datetime: [z.iso.datetime(), ['"2024-01-02T03:04:05Z"', '"2024-01-02T03:04:05.678Z"', '"2024-01-02T03:04Z"', '"2024-01-02T03:04:05+01:00"', '"2024-02-30T03:04:05Z"', '"2024-01-02 03:04:05Z"']],
  datetimeOffset: [z.iso.datetime({ offset: true }), ['"2024-01-02T03:04:05+01:00"', '"2024-01-02T03:04:05Z"', '"2024-01-02T03:04:05+0100"', '"2024-01-02T03:04:05+25:00"']],
  ipv4: [z.ipv4(), ['"1.2.3.4"', '"256.1.1.1"', '"01.2.3.4"', '"1.2.3"']],
  ipv6: [z.ipv6(), ['"::1"', '"2001:db8::ff"', '"1.2.3.4"', '"::ffff:1.2.3.4"', '"fe80::1%eth0"', '"12345::"']],
  base64: [z.base64(), ['"aGk="', '""', '"aGk"', '"a-_="', '"a==="']],
  number: [z.number(), ["1", "-1.5", "1e3", "1e400", '"1"', "null"]],
  numberRange: [z.number().min(1.5).lt(10), ["1", "1.5", "10", "9.99", "-3"]],
  numberGtMax: [z.number().gt(0).max(5), ["0", "5", "5.5", "0.0001"]],
  signs: [z.number().positive(), ["0", "1", "-1"]],
  negative: [z.number().negative(), ["0", "-1"]],
  nonnegative: [z.number().nonnegative(), ["0", "-1"]],
  nonpositive: [z.number().nonpositive(), ["0", "1"]],
  multipleOf: [z.number().multipleOf(0.1), ["0.3", "0.35", "1", "0", "-0.7"]],
  int: [z.int(), ["1", "1.0", "1e3", "1.5", "-0", "9007199254740991", "9007199254740992", "-9007199254740992", "1e300", '"1"', "null"]],
  intRange: [z.int().min(3, "Low").max(5).multipleOf(2), ["2", "3", "4", "7"]],
  int32: [z.int32(), ["2147483647", "2147483648", "-2147483649", "0.5"]],
  bool: [z.boolean(), ["true", "false", "0", '"true"', "null"]],
  enum: [z.enum(["a", "b"]), ['"a"', '"c"', "1", "null"]],
  enumMsg: [z.enum(["a", "b"], "Pick one"), ['"c"']],
  literal: [z.literal("a"), ['"a"', '"b"', "1"]],
  literalInt: [z.literal(5), ["5", "5.0", "6", '"5"']],
  literalBool: [z.literal(true), ["true", "false"]],
  nullable: [z.string().min(2).nullable(), ["null", '"a"', '"ab"']],
  array: [z.array(z.string()), ["[]", '["a","b"]', '["a",1,null]', "{}", "null"]],
  arraySize: [z.array(z.int()).min(1).max(2, "Too many"), ["[]", "[1]", "[1,2,3]", '["x",1,2]']],
  arrayLength: [z.array(z.int()).length(2), ["[1]", "[1,2]", "[1,2,3]"]],
  nonempty: [z.array(z.int()).nonempty("Need one"), ["[]", "[1]"]],
  object: [user, [
    '{"name":"Al","email":"a@b.co","note":null}',
    '{"name":"Al","email":"a@b.co","note":"x","age":18,"role":"admin"}',
    "{}", "[]", "null", '"x"',
    '{"note":1,"age":null,"email":1,"name":1}',
    '{"zz":1,"name":"A","yy":{"deep":[1]},"email":"a@b.co","note":null}',
    '{"NAME":"Al","name":"Al","email":"a@b.co","note":null}',
    '{"name":"Al","email":"a@b.co","note":null,"role":null}',
    '{"name":"Al","email":"a@b.co","note":null,"age":17.5}',
    '{"name":"Al","email":"a@b.co","note":null,"age":17}',
  ]],
  objectMsg: [z.strictObject({ a: z.string() }, "Bad object"), ["1", '{"a":"x","b":1}', '{"a":1}']],
  strip: [z.object({ a: z.string() }), ['{"b":[1,{"c":2}],"a":"x"}']],
  loose: [z.looseObject({ a: z.string() }), ['{"b":[1,{"c":2}],"a":"x"}', '{"b":1}']],
  partial: [user.partial(), ["{}", '{"name":"A"}']],
  pickOmitExtend: [user.pick({ name: true, email: true }).omit({ email: true }).extend({ id: z.int() }), ['{"name":"Al","id":1}', '{"name":"Al","id":"x","email":"a@b.co"}']],
  nested: [z.strictObject({ users: z.array(z.strictObject({ "a/b": z.string() })) }), ['{"users":[{"a/b":"x"},{"a/b":1,"q":2}]}']],
  record: [z.record(z.string().min(2), z.int()), ["{}", '{"aa":1}', '{"a":1,"bb":"x"}', "[]"]],
  recordEnum: [z.record(z.enum(["a", "b"]), z.int()), ['{"a":1,"b":2}', '{"a":1,"c":2}']],
  recursive: [node, ['{"name":"r","children":[{"name":"c","children":[]}]}', '{"name":"r","children":[{"name":1,"children":[{}]}]}']],
  any: [z.strictObject({ a: z.any(), b: z.any().optional() }), ['{"a":[1,{"b":null}]}', '{"a":null}', "{}"]],
  refine: [z.string().min(5).refine((v) => v !== "no", "Not allowed"), ['"no"', '"hello"', "1"]],
  refineDefaultMessage: [z.int().refine((v) => v % 2 === 1), ["2", "3"]],
  refineObject: [z.strictObject({ a: z.string().min(2), b: z.string() }).refine((v) => v.a === v.b, { error: "Must match", path: ["b"] }), ['{"a":"xx","b":"xx"}', '{"a":"xx","b":"y"}', '{"a":"x","b":"y"}', '{"a":1,"b":"y"}', '{"a":"xx","b":"y","c":1}']],
  refineArray: [z.array(z.int()).max(2).refine((v) => v.length !== 3, "Not three"), ["[1,2,3]", "[1]", '["x",1,2]']],
  errorFunc: [z.string().min(5, { error: (iss) => `Need ${iss.minimum}, got ${iss.input.length}` }), ['"abc"']],
  errorFuncFallback: [z.string({ error: (iss) => (iss.input === undefined ? "Required" : undefined) }), ["1"]],
  errorRequired: [z.strictObject({ a: z.string({ error: (iss) => (iss.input === undefined ? "Required" : undefined) }) }), ["{}", '{"a":1}']],
  tuple: [z.tuple([z.string(), z.int().min(2)]), ['["a",2]', '["a"]', '["a",1,2]', "[]", '"x"', "[1,1]", '["a",2,3,4]', "null"]],
  union: [z.union([z.string().min(3), z.int()]), ['"abc"', '"ab"', "1", "1.5", "true", "null", "{}"]],
  unionMsg: [z.union([z.string(), z.int()], "Text or number"), ["true"]],
  unionObjects: [z.strictObject({ u: z.union([z.strictObject({ a: z.string() }), z.strictObject({ b: z.int().min(3) })]), v: z.int().min(5) }),
    ['{"u":{"a":1},"v":1}', '{"u":{"b":1},"v":1}', '{"u":{},"v":9}', '{"u":{"c":1},"v":9}', '{"u":{"a":"x","c":1},"v":9}', "{}", '{"v":1,"u":{"b":4}}', '{"u":null,"v":5}']],
  unionNested: [z.union([z.array(z.union([z.int().min(2), z.boolean()])), z.string()]), ["[2,true]", "[1]", '["x"]', '[1,"x"]', "5"]],
  unionNullable: [z.union([z.string(), z.int()]).nullable(), ["null", "true"]],
  discriminated: [z.discriminatedUnion("type", [
    z.strictObject({ type: z.literal("a"), x: z.string().min(2) }),
    z.strictObject({ type: z.enum(["b", "c"]), y: z.int() })]),
    ['{"type":"a","x":"ok"}', '{"x":"ok","type":"a"}', '{"type":"a","x":"o"}', '{"type":"c","y":1}', '{"type":"zz"}', '{"type":1}', "{}", "null", "1", "[]", '{"type":"b","y":1,"z":1}', '{"typ\\u0065":"\\u0062","y":2}']],
  discriminatedMsg: [z.discriminatedUnion("t", [z.strictObject({ t: z.literal("a") })], "Pick one"), ['{"t":"b"}', "1"]],
  discriminatedInside: [z.strictObject({ p: z.array(z.discriminatedUnion("t", [z.strictObject({ t: z.literal("a"), n: z.int() }), z.strictObject({ t: z.literal("b") })])) }),
    ['{"p":[{"t":"b"},{"t":"a","n":"x"},{"t":"z"},{"t":"a","n":1}]}', '{"p":[1]}', "{}"]],
};

const out = {};
for (const [name, [schema, inputs]] of Object.entries(cases)) {
  out[name] = inputs.map((input) => {
    const r = schema.safeParse(JSON.parse(input));
    return r.success ? { input, value: r.data } : { input, issues: r.error.issues };
  });
}
console.log(JSON.stringify(out, null, 1));
