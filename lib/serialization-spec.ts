import assert from "node:assert/strict";
import { z } from "zod";
import {
  communityDetailsSchema,
  communityFormSchema,
  profileDetailsSchema,
  userFormSchema,
} from "../types/schemas";
import {
  deserializeWithFrontMatter,
  serializeWithFrontMatter,
  tryDeserializeWithFrontMatter,
} from "./serialization";
import { isSafeHttpUrl } from "./uris";

const testProfileSchema = z.object({
  bio: z.string().default(""),
  shortBio: z.string().default(""),
  location: z.string().default(""),
  skills: z.array(z.object({ name: z.string() })).default([]),
  socialMediaLinks: z
    .array(
      z.object({
        url: z
          .string()
          .trim()
          .url()
          .refine(isSafeHttpUrl, "URL must use http or https"),
      }),
    )
    .default([]),
});

// 1. Round-trip valid JSON frontmatter (exact wire format)
const serialized = serializeWithFrontMatter("Hello **Zenao**!", {
  shortBio: "Builder",
  location: "Paris",
  skills: [{ name: "Go" }, { name: "TypeScript" }],
  socialMediaLinks: [{ url: "https://zenao.io" }],
});
assert.ok(serialized.startsWith("---\n{\n"));
assert.ok(serialized.includes("\n---\nHello **Zenao**!"));

const parsed = deserializeWithFrontMatter({
  serialized,
  schema: testProfileSchema,
  contentFieldName: "bio",
});
assert.deepEqual(parsed, {
  bio: "Hello **Zenao**!",
  shortBio: "Builder",
  location: "Paris",
  skills: [{ name: "Go" }, { name: "TypeScript" }],
  socialMediaLinks: [{ url: "https://zenao.io" }],
});

// 2. CRLF wire format compatibility
const crlfSerialized =
  '---\r\n{"shortBio": "CRLF", "location": "Tokyo"}\r\n---\r\nLine 1\r\nLine 2';
const crlfParsed = deserializeWithFrontMatter({
  serialized: crlfSerialized,
  schema: testProfileSchema,
  contentFieldName: "bio",
});
assert.equal(crlfParsed.shortBio, "CRLF");
assert.equal(crlfParsed.location, "Tokyo");
assert.equal(crlfParsed.bio, "Line 1\r\nLine 2");

// 3. Plain text without frontmatter falls back cleanly
const plainText = "Just a regular user bio\nwith multiple lines.";
const plainParsed = deserializeWithFrontMatter({
  serialized: plainText,
  schema: testProfileSchema,
  contentFieldName: "bio",
});
assert.equal(plainParsed.bio, plainText);
assert.equal(plainParsed.shortBio, "");
assert.deepEqual(plainParsed.skills, []);

// 4. Legacy safe flat YAML fallback (no eval)
const legacyYaml = [
  "---",
  'shortBio: "Legacy builder"',
  "location: Lyon",
  "skills:",
  "  - name: Rust",
  "  - name: Go",
  "socialMediaLinks:",
  "  - url: https://samourai.world",
  "---",
  "Legacy markdown bio",
].join("\n");
const legacyParsed = deserializeWithFrontMatter({
  serialized: legacyYaml,
  schema: testProfileSchema,
  contentFieldName: "bio",
});
assert.deepEqual(legacyParsed, {
  bio: "Legacy markdown bio",
  shortBio: "Legacy builder",
  location: "Lyon",
  skills: [{ name: "Rust" }, { name: "Go" }],
  socialMediaLinks: [{ url: "https://samourai.world" }],
});

// 5. Malformed frontmatter falls back safely to plain { [contentFieldName]: serialized }
const malformedJsonAndYaml = "---\n{invalid json: [[[\n---\nbody";
const malformedParsed = deserializeWithFrontMatter({
  serialized: malformedJsonAndYaml,
  schema: testProfileSchema,
  contentFieldName: "bio",
});
assert.equal(malformedParsed.bio, malformedJsonAndYaml);
assert.equal(malformedParsed.shortBio, "");

// Unclosed frontmatter falls back to plain content
const unclosed = '---\n{"shortBio": "unclosed"}\nstill going';
const unclosedParsed = deserializeWithFrontMatter({
  serialized: unclosed,
  schema: testProfileSchema,
  contentFieldName: "bio",
});
assert.equal(unclosedParsed.bio, unclosed);
assert.equal(unclosedParsed.shortBio, "");

// Non-object JSON frontmatter falls back to plain content
const arrayFrontMatter = "---\n[1, 2, 3]\n---\nbody";
const arrayParsed = deserializeWithFrontMatter({
  serialized: arrayFrontMatter,
  schema: testProfileSchema,
  contentFieldName: "bio",
});
assert.equal(arrayParsed.bio, arrayFrontMatter);

// 6. Adversarial gray-matter RCE payloads (---js / ---javascript / !!js/function)
// MUST NEVER execute and must fall back safely.
const sentinelKey = "__zenao_rce_test_executed__";
const g = globalThis as Record<string, unknown>;
delete g[sentinelKey];

const rcePayloads = [
  `---js\n(function(){ globalThis["${sentinelKey}"] = true; return { shortBio: "pwned" }; })()\n---\nhello`,
  `---javascript\nglobalThis["${sentinelKey}"] = true;\n---\nhello`,
  `---js\r\nglobalThis["${sentinelKey}"] = true;\r\n---\r\nhello`,
  `---\nshortBio: !!js/function >\n  function() { globalThis["${sentinelKey}"] = true; }\n---\nhello`,
];

for (const payload of rcePayloads) {
  const res = deserializeWithFrontMatter({
    serialized: payload,
    schema: testProfileSchema,
    contentFieldName: "bio",
  });
  assert.equal(
    g[sentinelKey],
    undefined,
    `RCE executed for payload: ${payload}`,
  );
  assert.equal(res.bio, payload);
  assert.equal(res.shortBio, "");
}

// 7. Prototype pollution payload is stripped
const protoPayload =
  '---\n{"__proto__": {"polluted": true}, "shortBio": "safe"}\n---\nBody';
const protoParsed = deserializeWithFrontMatter({
  serialized: protoPayload,
  schema: testProfileSchema,
  contentFieldName: "bio",
});
assert.equal(protoParsed.shortBio, "safe");
assert.equal(({} as Record<string, unknown>).polluted, undefined);

// 8. Stored XSS URL protocols are rejected by isSafeHttpUrl and schema validation
assert.equal(isSafeHttpUrl("https://zenao.io/path?a=1"), true);
assert.equal(isSafeHttpUrl("http://localhost:3000"), true);
assert.equal(isSafeHttpUrl("javascript:alert(1)"), false);
assert.equal(isSafeHttpUrl("JAVASCRIPT:alert(1)"), false);
assert.equal(isSafeHttpUrl("  javascript:alert(1) "), false);
assert.equal(isSafeHttpUrl("data:text/html,<script>alert(1)</script>"), false);
assert.equal(isSafeHttpUrl("vbscript:msgbox(1)"), false);
assert.equal(isSafeHttpUrl("ftp://example.com"), false);
assert.equal(isSafeHttpUrl("not a url"), false);

const xssFrontMatter = serializeWithFrontMatter("Bio", {
  socialMediaLinks: [{ url: "javascript:alert(1)" }],
});
const xssDefault = {
  bio: "",
  shortBio: "",
  location: "",
  skills: [],
  socialMediaLinks: [],
};
const xssParsed = deserializeWithFrontMatter({
  serialized: xssFrontMatter,
  schema: testProfileSchema,
  defaultValue: xssDefault,
  contentFieldName: "bio",
});
assert.deepEqual(xssParsed, xssDefault);

// 9. Stored profile & community read schemas preserve all fields and valid https links
//    while safely stripping legacy non-HTTP (mailto:, tel:) and unsafe (javascript:) links.
{
  const portfolioItem = {
    id: "11111111-1111-4111-8111-111111111111",
    type: "image" as const,
    uploadedAt: "2026-01-15T00:00:00.000Z",
    uri: "https://zenao.io/work.png",
    name: "Showcase",
  };
  const experience = {
    title: "Staff Engineer",
    description: "Built resilient event platforms",
    start: { month: 1, year: 2024 },
    current: true,
    organization: "Zenao",
  };

  const legacyProfileSerialized = serializeWithFrontMatter(
    "Full markdown bio",
    {
      shortBio: "Event builder",
      location: "Paris",
      bannerUri: "https://zenao.io/banner.png",
      skills: [{ name: "Go" }, { name: "Security" }],
      experiences: [experience],
      portfolio: [portfolioItem],
      socialMediaLinks: [
        { url: "mailto:hello@zenao.io" },
        { url: "tel:+33123456789" },
        { url: "javascript:alert(1)" },
        { url: "https://zenao.io" },
      ],
    },
  );

  const legacyProfileParsed = deserializeWithFrontMatter({
    serialized: legacyProfileSerialized,
    schema: profileDetailsSchema,
    defaultValue: {
      bio: "",
      shortBio: "",
      location: "",
      bannerUri: "",
      skills: [],
      experiences: [],
      portfolio: [],
      socialMediaLinks: [],
    },
    contentFieldName: "bio",
  });

  assert.equal(legacyProfileParsed.bio, "Full markdown bio");
  assert.equal(legacyProfileParsed.shortBio, "Event builder");
  assert.equal(legacyProfileParsed.location, "Paris");
  assert.equal(legacyProfileParsed.bannerUri, "https://zenao.io/banner.png");
  assert.deepEqual(legacyProfileParsed.skills, [
    { name: "Go" },
    { name: "Security" },
  ]);
  assert.equal(legacyProfileParsed.experiences.length, 1);
  assert.equal(legacyProfileParsed.experiences[0].title, "Staff Engineer");
  assert.equal(legacyProfileParsed.portfolio.length, 1);
  assert.equal(legacyProfileParsed.portfolio[0].name, "Showcase");
  assert.deepEqual(legacyProfileParsed.socialMediaLinks, [
    { url: "https://zenao.io" },
  ]);

  const legacyCommunitySerialized = serializeWithFrontMatter(
    "Community markdown description",
    {
      shortDescription: "Builders collective",
      portfolio: [portfolioItem],
      socialMediaLinks: [
        { url: "mailto:team@zenao.io" },
        { url: "javascript:alert(1)" },
        { url: "https://samourai.world" },
      ],
    },
  );

  const legacyCommunityParsed = deserializeWithFrontMatter({
    serialized: legacyCommunitySerialized,
    schema: communityDetailsSchema,
    defaultValue: {
      description: "",
      shortDescription: "",
      portfolio: [],
      socialMediaLinks: [],
    },
    contentFieldName: "description",
  });

  assert.equal(
    legacyCommunityParsed.description,
    "Community markdown description",
  );
  assert.equal(legacyCommunityParsed.shortDescription, "Builders collective");
  assert.equal(legacyCommunityParsed.portfolio.length, 1);
  assert.deepEqual(legacyCommunityParsed.socialMediaLinks, [
    { url: "https://samourai.world" },
  ]);

  // Form submit schemas remain strict and reject non-HTTP schemes on write.
  assert.equal(
    userFormSchema.safeParse({
      displayName: "Alice",
      avatarUri: "https://zenao.io/avatar.png",
      bio: "Hello",
      skills: [],
      socialMediaLinks: [{ url: "mailto:alice@zenao.io" }],
    }).success,
    false,
  );
  assert.equal(
    communityFormSchema.safeParse({
      displayName: "Zenao Builders",
      description: "A community for event organizers",
      avatarUri: "https://zenao.io/avatar.png",
      bannerUri: "",
      administrators: [{ email: "admin@zenao.io" }],
      socialMediaLinks: [{ url: "javascript:alert(1)" }],
    }).success,
    false,
  );
}

// 9. Historical js-yaml / gray-matter folded (>-) and literal (|-) block scalars
//    must round-trip cleanly on both community and profile records without data loss.
{
  const longDescription = "A".repeat(920);
  const foldedShortDescription =
    "A long historical community tagline wrapped across multiple lines by js-yaml when exceeding eighty columns.";
  const historicalCommunityYaml = [
    "---",
    "shortDescription: >-",
    "  A long historical community tagline wrapped across multiple lines by js-yaml",
    "  when exceeding eighty columns.",
    "portfolio: []",
    "socialMediaLinks:",
    "  - url: https://zenao.io",
    "---",
    longDescription,
  ].join("\n");

  const decodedCommunity = tryDeserializeWithFrontMatter({
    serialized: historicalCommunityYaml,
    schema: communityDetailsSchema,
    defaultValue: {
      description: "",
      shortDescription: "",
      portfolio: [],
      socialMediaLinks: [],
    },
    contentFieldName: "description",
  });

  assert.equal(decodedCommunity.ok, true);
  assert.equal(decodedCommunity.data.description.length, 920);
  assert.equal(decodedCommunity.data.description, longDescription);
  assert.equal(decodedCommunity.data.shortDescription, foldedShortDescription);
  assert.deepEqual(decodedCommunity.data.socialMediaLinks, [
    { url: "https://zenao.io" },
  ]);

  // Simulate adding one portfolio item and re-serializing (must preserve all fields).
  const resavedCommunity = serializeWithFrontMatter(
    decodedCommunity.data.description,
    {
      shortDescription: decodedCommunity.data.shortDescription,
      portfolio: [
        ...decodedCommunity.data.portfolio,
        {
          id: "11111111-1111-4111-8111-111111111111",
          name: "New Clip",
          type: "image" as const,
          uri: "https://zenao.io/clip.png",
          uploadedAt: new Date("2026-12-29T00:00:00.000Z"),
        },
      ],
      socialMediaLinks: decodedCommunity.data.socialMediaLinks,
    },
  );
  const reloadedCommunity = tryDeserializeWithFrontMatter({
    serialized: resavedCommunity,
    schema: communityDetailsSchema,
    contentFieldName: "description",
  });
  assert.equal(reloadedCommunity.ok, true);
  assert.equal(reloadedCommunity.data.description.length, 920);
  assert.equal(reloadedCommunity.data.shortDescription, foldedShortDescription);
  assert.equal(reloadedCommunity.data.portfolio.length, 1);
  assert.equal(reloadedCommunity.data.socialMediaLinks.length, 1);

  const longBio = "B".repeat(920);
  const historicalProfileYaml = [
    "---",
    "shortBio: >-",
    "  Building resilient open event infrastructure for autonomous communities",
    "  across Europe and beyond.",
    "location: Paris, France",
    "bannerUri: https://zenao.io/banner.png",
    "socialMediaLinks:",
    "  - url: https://samourai.world",
    "experiences:",
    "  - title: Principal Architect",
    "    description: |-",
    "      Line one of experience.",
    "      Line two of experience.",
    "    current: true",
    "    start:",
    "      month: 1",
    "      year: 2024",
    "    organization: Samourai Coop",
    "skills:",
    "  - name: Systems",
    "portfolio: []",
    "---",
    longBio,
  ].join("\n");

  const decodedProfile = tryDeserializeWithFrontMatter({
    serialized: historicalProfileYaml,
    schema: profileDetailsSchema,
    defaultValue: {
      bio: "",
      socialMediaLinks: [],
      location: "",
      shortBio: "",
      bannerUri: "",
      experiences: [],
      skills: [],
      portfolio: [],
    },
    contentFieldName: "bio",
  });

  assert.equal(decodedProfile.ok, true);
  assert.equal(decodedProfile.data.bio.length, 920);
  assert.equal(
    decodedProfile.data.shortBio,
    "Building resilient open event infrastructure for autonomous communities across Europe and beyond.",
  );
  assert.equal(decodedProfile.data.socialMediaLinks.length, 1);
  assert.equal(
    decodedProfile.data.experiences[0].description,
    "Line one of experience.\nLine two of experience.",
  );

  // Unparseable frontmatter exceeding the 1,000-char bio limit MUST report ok: false
  // so destructive portfolio saves abort, while still preserving the body for display.
  const corruptedFrontMatter = `---\n!!js/function >\n  function() { return "${"x".repeat(120)}"; }\n---\n${longBio}`;
  const failedDecode = tryDeserializeWithFrontMatter({
    serialized: corruptedFrontMatter,
    schema: profileDetailsSchema,
    defaultValue: {
      bio: "",
      socialMediaLinks: [],
      location: "",
      shortBio: "",
      bannerUri: "",
      experiences: [],
      skills: [],
      portfolio: [],
    },
    contentFieldName: "bio",
  });
  assert.equal(failedDecode.ok, false);
  // Even on failure, plain content body is preserved safely for read display.
  assert.equal(failedDecode.data.bio, longBio);
}

console.log("serialization-spec: all assertions passed");
