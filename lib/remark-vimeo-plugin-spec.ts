import assert from "node:assert/strict";
import type { Paragraph, Root } from "mdast";
import { extractVimeoId, remarkVimeoEmbed } from "./remark-vimeo-plugin";

// 1. Valid explicit Vimeo URLs
assert.equal(extractVimeoId("https://vimeo.com/12345678"), "12345678");
assert.equal(extractVimeoId("http://vimeo.com/12345678"), "12345678");
assert.equal(
  extractVimeoId("https://www.vimeo.com/12345678?share=copy"),
  "12345678",
);
assert.equal(
  extractVimeoId("https://vimeo.com/12345678/abcdef1234"),
  "12345678",
);
assert.equal(
  extractVimeoId("https://vimeo.com/channels/staffpicks/12345678"),
  "12345678",
);
assert.equal(
  extractVimeoId("https://vimeo.com/groups/shortfilms/videos/12345678"),
  "12345678",
);
assert.equal(
  extractVimeoId("https://vimeo.com/album/3953262/video/12345678"),
  "12345678",
);
assert.equal(
  extractVimeoId("https://vimeo.com/showcase/3953262/video/12345678"),
  "12345678",
);
assert.equal(
  extractVimeoId("https://vimeo.com/manage/videos/12345678"),
  "12345678",
);
assert.equal(
  extractVimeoId("https://player.vimeo.com/video/12345678"),
  "12345678",
);
assert.equal(
  extractVimeoId("https://player.vimeo.com/video/12345678?badge=0"),
  "12345678",
);
assert.equal(extractVimeoId("vimeo.com/12345678"), "12345678");
assert.equal(extractVimeoId("player.vimeo.com/video/12345678"), "12345678");

// 2. Non-Vimeo URLs, meeting links, ticket links, and numbers MUST NOT match
const nonVimeoInputs = [
  "https://us02web.zoom.us/j/81234567890",
  "https://us02web.zoom.us/j/81234567890?pwd=abc",
  "https://www.eventbrite.com/e/zenao-gathering-tickets-123456789012",
  "+33123456789",
  "0612345678",
  "12345678",
  "https://notvimeo.com/12345678",
  "https://evil.example/redirect?url=https://vimeo.com/12345678",
  "javascript:vimeo.com/12345678",
  "https://vimeo.com/",
  "https://vimeo.com/about",
  "https://player.vimeo.com/12345678",
  "",
];
for (const input of nonVimeoInputs) {
  assert.equal(
    extractVimeoId(input),
    null,
    `expected non-Vimeo input not to match: ${input}`,
  );
}

// 3. MDAST plugin transform converts Vimeo paragraphs only and leaves Zoom/Eventbrite/phones intact
const runPlugin = (tree: Root): Root => {
  const transformer = remarkVimeoEmbed.call({} as never, undefined) as (
    tree: Root,
  ) => void;
  transformer(tree);
  return tree;
};

const makeLinkParagraph = (url: string): Paragraph => ({
  type: "paragraph",
  children: [{ type: "link", url, children: [{ type: "text", value: url }] }],
});

const makeTextParagraph = (value: string): Paragraph => ({
  type: "paragraph",
  children: [{ type: "text", value }],
});

const tree: Root = {
  type: "root",
  children: [
    makeLinkParagraph("https://vimeo.com/987654321"),
    makeLinkParagraph("https://us02web.zoom.us/j/81234567890"),
    makeLinkParagraph("https://www.eventbrite.com/e/launch-987654321098"),
    makeTextParagraph("+33123456789"),
  ],
};

runPlugin(tree);

// First child becomes responsive Vimeo embed
const vimeoNode = tree.children[0] as Paragraph;
assert.equal(vimeoNode.data?.hName, "div");
const hChildren = (
  vimeoNode.data as {
    hChildren?: Array<{ properties?: Record<string, unknown> }>;
  }
)?.hChildren;
assert.equal(
  hChildren?.[0]?.properties?.src,
  "https://player.vimeo.com/video/987654321",
);

// Zoom, Eventbrite, and phone paragraphs remain untouched
for (const idx of [1, 2, 3]) {
  const node = tree.children[idx] as Paragraph;
  assert.equal(
    node.data,
    undefined,
    `expected node ${idx} to remain unmodified`,
  );
}

console.log("remark-vimeo-plugin-spec: all assertions passed");
