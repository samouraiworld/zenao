import assert from "node:assert/strict";
import { z } from "zod";
import {
  communityDetailsSchema,
  communityFormSchema,
  normalizePortfolioItemName,
  PORTFOLIO_ITEM_NAME_MAX_LENGTH,
  portfolioItemSchema,
  profileDetailsSchema,
  userFormSchema,
} from "../types/schemas";
import {
  areFormValuesEqual,
  buildCommunityRevision,
  buildProfileRevision,
  canCommitEditorSave,
  getRevisionSyncAction,
  runSingleFlight,
  shouldApplyPortfolioSaveResult,
} from "./editor-revision";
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
  // so destructive saves abort, while still preserving the body for display.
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

  // Full profile save-and-reload round trip preserves bio, metadata, and added portfolio item.
  const resavedProfile = serializeWithFrontMatter(decodedProfile.data.bio, {
    socialMediaLinks: decodedProfile.data.socialMediaLinks,
    location: decodedProfile.data.location,
    shortBio: decodedProfile.data.shortBio,
    bannerUri: decodedProfile.data.bannerUri,
    experiences: decodedProfile.data.experiences,
    skills: decodedProfile.data.skills,
    portfolio: [
      ...decodedProfile.data.portfolio,
      {
        id: "22222222-2222-4222-8222-222222222222",
        name: "Live Set",
        type: "image" as const,
        uri: "https://zenao.io/live.png",
        uploadedAt: new Date("2026-12-30T00:00:00.000Z"),
      },
    ],
  });
  const reloadedProfile = tryDeserializeWithFrontMatter({
    serialized: resavedProfile,
    schema: profileDetailsSchema,
    contentFieldName: "bio",
  });
  assert.equal(reloadedProfile.ok, true);
  assert.equal(reloadedProfile.data.bio, longBio);
  assert.equal(reloadedProfile.data.shortBio, decodedProfile.data.shortBio);
  assert.equal(reloadedProfile.data.location, "Paris, France");
  assert.equal(reloadedProfile.data.experiences.length, 1);
  assert.equal(reloadedProfile.data.skills.length, 1);
  assert.equal(reloadedProfile.data.socialMediaLinks.length, 1);
  assert.equal(reloadedProfile.data.portfolio.length, 1);
  assert.equal(reloadedProfile.data.portfolio[0].name, "Live Set");
}

// 10. Historical js-yaml 3.14.1 YAML 1.2 double-quoted escapes (\U, \x, \_, \e, \0, \a, \v, \N, \L, \P)
//     must decode identically to js-yaml without falling back or losing metadata.
{
  const longBio = "C".repeat(920);
  const emojiAndNbspProfile = [
    "---",
    'shortBio: "Builder \\U0001F680 Paris\\_France"',
    'location: "Lyon\\xA0\\U0001F3B5"',
    "bannerUri: https://zenao.io/banner.png",
    "socialMediaLinks:",
    "  - url: https://zenao.io",
    "experiences: []",
    "skills:",
    '  - name: "Audio \\U0001F3B5 Mixing"',
    "portfolio:",
    "  - id: 33333333-3333-4333-8333-333333333333",
    '    name: "Flyer\\_final \\U0001F680.png"',
    "    type: image",
    "    uri: https://zenao.io/flyer.png",
    "    uploadedAt: 2025-10-01T12:00:00.000Z",
    "---",
    longBio,
  ].join("\n");

  const decodedProfile = tryDeserializeWithFrontMatter({
    serialized: emojiAndNbspProfile,
    schema: profileDetailsSchema,
    contentFieldName: "bio",
  });
  assert.equal(decodedProfile.ok, true);
  assert.equal(decodedProfile.data.shortBio, "Builder 🚀 Paris\u00A0France");
  assert.equal(decodedProfile.data.location, "Lyon\u00A0🎵");
  assert.deepEqual(decodedProfile.data.skills, [{ name: "Audio 🎵 Mixing" }]);
  assert.equal(decodedProfile.data.portfolio.length, 1);
  assert.equal(
    decodedProfile.data.portfolio[0].name,
    "Flyer\u00A0final 🚀.png",
  );
  assert.equal(decodedProfile.data.socialMediaLinks.length, 1);
  assert.equal(decodedProfile.data.bio, longBio);

  // Full YAML 1.2 escape table coverage
  const allEscapesYaml = [
    "---",
    'shortBio: "\\0\\a\\b\\t\\n\\v\\f\\r\\e\\ \\"\\/\\\\\\N\\_\\L\\P\\x41\\u00E9\\U0001F680"',
    "---",
    "body",
  ].join("\n");
  const allEscapesParsed = tryDeserializeWithFrontMatter({
    serialized: allEscapesYaml,
    schema: testProfileSchema,
    contentFieldName: "bio",
  });
  assert.equal(allEscapesParsed.ok, true);
  assert.equal(
    allEscapesParsed.data.shortBio,
    '\u0000\u0007\b\t\n\v\f\r\u001B "/\\\u0085\u00A0\u2028\u2029Aé🚀',
  );

  // Invalid YAML escapes & unescaped inner quotes MUST be rejected (ok: false)
  const invalidQuotedCases = [
    '---\nshortBio: "bad \\q escape"\n---\nbody',
    '---\nshortBio: "out of range \\U00110000"\n---\nbody',
    '---\nshortBio: "lone surrogate \\U0000D800"\n---\nbody',
    '---\nshortBio: "foo" "bar"\n---\nbody',
    "---\nshortBio: 'foo' 'bar'\n---\nbody",
  ];
  for (const invalidCase of invalidQuotedCases) {
    const res = tryDeserializeWithFrontMatter({
      serialized: invalidCase,
      schema: testProfileSchema,
      contentFieldName: "bio",
    });
    assert.equal(res.ok, false, `Expected failure for: ${invalidCase}`);
  }
}

// 11. Folded >2- block scalars with leading blank lines and more-indented content
//     must NOT emit an extra leading newline, and Unicode NBSP must not be stripped.
{
  const longBio = "D".repeat(920);
  // Original 200-char shortBio: "\n " + 198 "a"s -> js-yaml dumps as >2- with 1 leading blank line
  const expected200 = "\n " + "a".repeat(198);
  assert.equal(expected200.length, 200);
  const foldedLeadingBlankYaml = [
    "---",
    "shortBio: >2-",
    "",
    `   ${"a".repeat(198)}`,
    "socialMediaLinks:",
    "  - url: https://zenao.io",
    "---",
    longBio,
  ].join("\n");

  const decoded200 = tryDeserializeWithFrontMatter({
    serialized: foldedLeadingBlankYaml,
    schema: profileDetailsSchema,
    contentFieldName: "bio",
  });
  assert.equal(decoded200.ok, true);
  assert.equal(decoded200.data.shortBio.length, 200);
  assert.equal(decoded200.data.shortBio, expected200);
  assert.equal(decoded200.data.bio, longBio);
  assert.equal(decoded200.data.socialMediaLinks.length, 1);

  // Two leading blank lines before a more-indented line -> exactly 2 leading newlines
  const twoLeadingBlanksYaml = [
    "---",
    "shortBio: >2-",
    "",
    "",
    "   indented",
    "---",
    "body",
  ].join("\n");
  const decodedTwoBlanks = tryDeserializeWithFrontMatter({
    serialized: twoLeadingBlanksYaml,
    schema: testProfileSchema,
    contentFieldName: "bio",
  });
  assert.equal(decodedTwoBlanks.ok, true);
  assert.equal(decodedTwoBlanks.data.shortBio, "\n\n indented");

  // Blank line between normal line and more-indented line still preserves both breaks
  const midBlankMoreIndentedYaml = [
    "---",
    "shortBio: >-",
    "  normal line",
    "",
    "    indented line",
    "---",
    "body",
  ].join("\n");
  const decodedMidBlank = tryDeserializeWithFrontMatter({
    serialized: midBlankMoreIndentedYaml,
    schema: testProfileSchema,
    contentFieldName: "bio",
  });
  assert.equal(decodedMidBlank.ok, true);
  assert.equal(decodedMidBlank.data.shortBio, "normal line\n\n  indented line");

  // Block scalar with keep chomp (|+) at the very end of frontmatter must not
  // count the frontmatter delimiter newline as an extra trailing blank line.
  const keepAtEofYaml = [
    "---",
    "skills:",
    "  - name: |+",
    "      &",
    "---",
    "body",
  ].join("\n");
  const decodedKeepAtEof = tryDeserializeWithFrontMatter({
    serialized: keepAtEofYaml,
    schema: testProfileSchema,
    contentFieldName: "bio",
  });
  assert.equal(decodedKeepAtEof.ok, true);
  assert.deepEqual(decodedKeepAtEof.data.skills, [{ name: "&\n" }]);

  // Exotic Unicode spaces (U+00A0) are not YAML whitespace and must not be stripped
  const nbspLineYaml = [
    "---",
    "shortBio: |-",
    "  line1",
    "  \u00A0",
    "  line2",
    "location: \u00A0Paris\u00A0",
    "---",
    "body",
  ].join("\n");
  const decodedNbsp = tryDeserializeWithFrontMatter({
    serialized: nbspLineYaml,
    schema: testProfileSchema,
    contentFieldName: "bio",
  });
  assert.equal(decodedNbsp.ok, true);
  assert.equal(decodedNbsp.data.shortBio, "line1\n\u00A0\nline2");
  assert.equal(decodedNbsp.data.location, "\u00A0Paris\u00A0");
}

// 12. Community description limit alignment:
//     existing >1,000-char legacy records decode cleanly (ok: true, metadata preserved),
//     while communityFormSchema caps new/edited writes at 1,000 chars.
{
  const overLimitDescription = "E".repeat(1250);
  const longCommunitySerialized = serializeWithFrontMatter(
    overLimitDescription,
    {
      shortDescription: "Long-form community",
      portfolio: [
        {
          id: "44444444-4444-4444-8444-444444444444",
          name: "Banner",
          type: "image" as const,
          uri: "https://zenao.io/b.png",
          uploadedAt: "2026-01-01T00:00:00.000Z",
        },
      ],
      socialMediaLinks: [{ url: "https://zenao.io" }],
    },
  );
  const decodedLongCommunity = tryDeserializeWithFrontMatter({
    serialized: longCommunitySerialized,
    schema: communityDetailsSchema,
    contentFieldName: "description",
  });
  assert.equal(decodedLongCommunity.ok, true);
  assert.equal(decodedLongCommunity.data.description.length, 1250);
  assert.equal(
    decodedLongCommunity.data.shortDescription,
    "Long-form community",
  );
  assert.equal(decodedLongCommunity.data.portfolio.length, 1);
  assert.equal(decodedLongCommunity.data.socialMediaLinks.length, 1);

  assert.equal(
    communityFormSchema.safeParse({
      displayName: "Zenao Builders",
      description: overLimitDescription,
      avatarUri: "https://zenao.io/avatar.png",
      bannerUri: "",
      administrators: [{ email: "admin@zenao.io" }],
      socialMediaLinks: [],
    }).success,
    false,
  );
  assert.equal(
    communityFormSchema.safeParse({
      displayName: "Zenao Builders",
      description: "E".repeat(1000),
      avatarUri: "https://zenao.io/avatar.png",
      bannerUri: "",
      administrators: [{ email: "admin@zenao.io" }],
      socialMediaLinks: [],
    }).success,
    true,
  );
}

// 13. Linear-time whitespace trimming: 50,000 inner spaces must not trigger
//     quadratic regex backtracking (ReDoS guard).
{
  const innerSpacesYaml = `---\nshortBio: "a${" ".repeat(49_960)}b"\n---\nbody`;
  const startedAt = performance.now();
  const res = tryDeserializeWithFrontMatter({
    serialized: innerSpacesYaml,
    schema: testProfileSchema,
    contentFieldName: "bio",
  });
  const elapsedMs = performance.now() - startedAt;
  assert.equal(res.ok, true);
  assert.equal(res.data.shortBio.length, 49_962);
  assert.ok(
    elapsedMs < 200,
    `Expected linear-time decode (< 200 ms), took ${elapsedMs.toFixed(1)} ms`,
  );

  // Also exercise unparseable frontmatter block with ~50,000 inner spaces.
  const hostileSpaces = `---\nfoo${" ".repeat(49_960)}bar\n---\nbody`;
  const hostileStart = performance.now();
  const hostileRes = tryDeserializeWithFrontMatter({
    serialized: hostileSpaces,
    schema: testProfileSchema,
    contentFieldName: "bio",
  });
  const hostileElapsedMs = performance.now() - hostileStart;
  assert.equal(hostileRes.ok, false);
  assert.ok(
    hostileElapsedMs < 200,
    `Expected linear-time hostile decode (< 200 ms), took ${hostileElapsedMs.toFixed(1)} ms`,
  );
}

// 14. Duplicate YAML mapping keys must be rejected (matching js-yaml 3.14.1)
//     so later keys cannot silently wipe earlier metadata like portfolio entries.
{
  const dupTopLevelYaml = [
    "---",
    "shortDescription: Keep me",
    "portfolio:",
    "  - id: 55555555-5555-4555-8555-555555555555",
    "    name: Existing item",
    "    type: image",
    "    uri: https://zenao.io/existing.png",
    "    uploadedAt: 2025-10-01T12:00:00.000Z",
    "portfolio: []",
    "---",
    "Community body",
  ].join("\n");
  const dupTopRes = tryDeserializeWithFrontMatter({
    serialized: dupTopLevelYaml,
    schema: communityDetailsSchema,
    contentFieldName: "description",
  });
  assert.equal(dupTopRes.ok, false);

  const dupInlineItemYaml = [
    "---",
    "skills:",
    "  - name: Go",
    "    name: Rust",
    "---",
    "Profile body",
  ].join("\n");
  const dupInlineRes = tryDeserializeWithFrontMatter({
    serialized: dupInlineItemYaml,
    schema: testProfileSchema,
    contentFieldName: "bio",
  });
  assert.equal(dupInlineRes.ok, false);
}

// 15. Portfolio media name normalization & recovery of legacy oversized names (> 100 chars)
{
  const oversizedVideoUrl =
    "https://www.youtube.com/watch?v=dQw4w9WgXcQ&list=PL123456789012345678901234567890123456789012345678901234567890123456";
  assert.ok(oversizedVideoUrl.length > PORTFOLIO_ITEM_NAME_MAX_LENGTH);

  const normalizedName = normalizePortfolioItemName(oversizedVideoUrl, "video");
  assert.ok(normalizedName.length > 0);
  assert.ok(normalizedName.length <= PORTFOLIO_ITEM_NAME_MAX_LENGTH);

  // Surrogate pair boundary check: emoji straddling index 99..100 must not produce a lone surrogate.
  const emojiAtBoundary = "a".repeat(99) + "🚀tail";
  const normalizedEmoji = normalizePortfolioItemName(emojiAtBoundary, "image");
  assert.equal(normalizedEmoji, "a".repeat(99));
  assert.equal(
    portfolioItemSchema.safeParse({
      id: "66666666-6666-4666-8666-666666666666",
      type: "video",
      name: normalizedName,
      uri: oversizedVideoUrl,
      uploadedAt: new Date("2026-12-30T00:00:00.000Z"),
    }).success,
    true,
  );

  // Existing stored record with an oversized portfolio item name (> 100 chars)
  // must still decode cleanly (ok: true) and pass userFormSchema so the owner is never locked out.
  const legacyOversizedPortfolio = serializeWithFrontMatter("Profile bio", {
    shortBio: "Musician",
    location: "Paris",
    bannerUri: "",
    socialMediaLinks: [{ url: "https://zenao.io" }],
    experiences: [],
    skills: [{ name: "Audio" }],
    portfolio: [
      {
        id: "77777777-7777-4777-8777-777777777777",
        type: "video",
        name: oversizedVideoUrl,
        uri: oversizedVideoUrl,
        uploadedAt: "2026-01-01T00:00:00.000Z",
      },
    ],
  });
  const decodedLegacyPortfolio = tryDeserializeWithFrontMatter({
    serialized: legacyOversizedPortfolio,
    schema: profileDetailsSchema,
    contentFieldName: "bio",
  });
  assert.equal(decodedLegacyPortfolio.ok, true);
  assert.equal(decodedLegacyPortfolio.data.portfolio.length, 1);
  assert.equal(
    decodedLegacyPortfolio.data.portfolio[0].name,
    oversizedVideoUrl,
  );
  assert.equal(
    userFormSchema.safeParse({
      displayName: "DJ Zenao",
      avatarUri: "https://zenao.io/avatar.png",
      ...decodedLegacyPortfolio.data,
    }).success,
    true,
  );
}

// 16. Linear-time folded YAML scalar decoding (~50,000 chars)
{
  const foldedLines = Array.from(
    { length: 2500 },
    (_, i) => `  word${i} abcdefgh`,
  ).join("\n");
  const folded50k = `---\nshortBio: >-\n${foldedLines}\n---\nbody`;
  const start = performance.now();
  const res = tryDeserializeWithFrontMatter({
    serialized: folded50k,
    schema: testProfileSchema,
    contentFieldName: "bio",
  });
  const elapsedMs = performance.now() - start;
  assert.equal(res.ok, true);
  assert.ok(res.data.shortBio.startsWith("word0 abcdefgh word1 "));
  assert.ok(
    elapsedMs < 150,
    `Expected linear-time folded scalar decode (< 150 ms), took ${elapsedMs.toFixed(1)} ms`,
  );
}

// 17. Editor revision synchronization: save -> edit -> save again, dirty draft preservation,
//     async refresh rejection during await, and late portfolio save completion.
{
  const revA = buildCommunityRevision({
    displayName: "Zenao",
    avatarUri: "https://zenao.io/a.png",
    bannerUri: "",
    administrators: ["admin@zenao.io"],
    serializedDescription: "desc-a",
  });
  const revB = buildCommunityRevision({
    displayName: "Zenao v2",
    avatarUri: "https://zenao.io/a.png",
    bannerUri: "",
    administrators: ["admin@zenao.io"],
    serializedDescription: "desc-b",
  });

  // Failed decode -> invalidates synced revision
  assert.equal(
    getRevisionSyncAction({
      decodedOk: false,
      syncedRevision: revA,
      recordRevision: revA,
      isDirty: false,
    }),
    "invalidate",
  );

  // Recovery from failed decode (syncedRevision === null) MUST reset even if user typed earlier
  assert.equal(
    getRevisionSyncAction({
      decodedOk: true,
      syncedRevision: null,
      recordRevision: revA,
      isDirty: true,
    }),
    "reset",
  );

  // Remote refresh while user has unsaved draft edits MUST keep draft (do not erase)
  assert.equal(
    getRevisionSyncAction({
      decodedOk: true,
      syncedRevision: revA,
      recordRevision: revB,
      isDirty: true,
    }),
    "keep",
  );

  // Remote refresh when clean (e.g. after save + query invalidation) resets cleanly to revB
  assert.equal(
    getRevisionSyncAction({
      decodedOk: true,
      syncedRevision: revA,
      recordRevision: revB,
      isDirty: false,
    }),
    "reset",
  );

  // Consecutive save -> edit -> save again stays submittable on revA AND after revB refresh
  assert.equal(
    canCommitEditorSave({
      decodedOk: true,
      syncedRevision: revA,
      syncedRevisionRef: revA,
      expectedRevision: revA,
      latestDecodedOk: true,
      latestRevision: revA,
    }),
    true,
  );

  // Async race: revB arrives during await getToken() -> commit MUST be rejected
  assert.equal(
    canCommitEditorSave({
      decodedOk: true,
      syncedRevision: revA,
      syncedRevisionRef: revA,
      expectedRevision: revA,
      latestDecodedOk: true,
      latestRevision: revB,
    }),
    false,
  );

  // Profile revision includes displayName & avatarUri alongside serializedBio
  const profA = buildProfileRevision({
    displayName: "Alice",
    avatarUri: "https://zenao.io/1.png",
    serializedBio: "bio",
  });
  const profB = buildProfileRevision({
    displayName: "Alice Renamed",
    avatarUri: "https://zenao.io/1.png",
    serializedBio: "bio",
  });
  assert.notEqual(profA, profB);

  // Late portfolio save completion: must NOT overwrite localPortfolio when cache moved to revB
  assert.equal(
    shouldApplyPortfolioSaveResult({
      latestCanSave: true,
      latestRevision: revB,
      expectedRevision: revA,
    }),
    false,
  );
  assert.equal(
    shouldApplyPortfolioSaveResult({
      latestCanSave: true,
      latestRevision: revA,
      expectedRevision: revA,
    }),
    true,
  );

  // Key-order-independent structural equality prevents false in-flight edit detection
  assert.equal(
    areFormValuesEqual(
      {
        displayName: "Zenao",
        description: "Body",
        administrators: [{ email: "a@zenao.io" }],
      },
      {
        administrators: [{ email: "a@zenao.io" }],
        description: "Body",
        displayName: "Zenao",
      },
    ),
    true,
  );
  assert.equal(
    areFormValuesEqual(
      { displayName: "Zenao", description: "Body" },
      { displayName: "Zenao", description: "Body + in-flight typing" },
    ),
    false,
  );

  // Community revision distinguishes refreshed administrator IDs even if emails lag
  const revWithTwoIds = buildCommunityRevision({
    displayName: "Zenao",
    avatarUri: "",
    bannerUri: "",
    administrators: ["a@zenao.io", "b@zenao.io"],
    administratorIds: ["id-1", "id-2"],
    serializedDescription: "desc-a",
  });
  const revWithThreeIds = buildCommunityRevision({
    displayName: "Zenao",
    avatarUri: "",
    bannerUri: "",
    administrators: ["a@zenao.io", "b@zenao.io"],
    administratorIds: ["id-1", "id-2", "id-3"],
    serializedDescription: "desc-a",
  });
  assert.notEqual(revWithTwoIds, revWithThreeIds);
}

// 18. Single-flight save guard prevents concurrent submissions from racing and
//     completing out of order (reversed completion order regression).
async function runSingleFlightAssertions() {
  const lock = { current: false };
  const writes: string[] = [];
  let releaseEarlier!: () => void;
  const earlierGate = new Promise<void>((resolve) => {
    releaseEarlier = resolve;
  });

  const earlierPromise = runSingleFlight(lock, async () => {
    await earlierGate;
    writes.push("Earlier");
  });
  assert.equal(lock.current, true);

  // Overlapping submission during the first save's pre-mutation await is refused synchronously.
  const overlappingRan = await runSingleFlight(lock, async () => {
    writes.push("Newest");
  });
  assert.equal(overlappingRan, false);
  assert.equal(writes.length, 0);

  releaseEarlier();
  assert.equal(await earlierPromise, true);
  assert.equal(lock.current, false);
  assert.deepEqual(writes, ["Earlier"]);

  // Lock releases cleanly after a rejected save so subsequent saves succeed.
  await assert.rejects(
    runSingleFlight(lock, async () => {
      throw new Error("transient network error");
    }),
    /transient network error/,
  );
  assert.equal(lock.current, false);

  const followUpRan = await runSingleFlight(lock, async () => {
    writes.push("Newest");
  });
  assert.equal(followUpRan, true);
  assert.deepEqual(writes, ["Earlier", "Newest"]);
}

runSingleFlightAssertions()
  .then(() => {
    console.log("serialization-spec: all assertions passed");
  })
  .catch((err) => {
    console.error(err);
    process.exit(1);
  });
