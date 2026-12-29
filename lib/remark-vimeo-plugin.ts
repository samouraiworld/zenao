import { visit } from "unist-util-visit";
import type { Plugin } from "unified";
import type { Root, Paragraph, Link, Text } from "mdast";

interface RemarkVimeoEmbedOptions {
  responsive?: boolean;
  width?: number | string;
  height?: number | string;
  aspectRatio?: number;
  className?: string;
  allow?: string;
}

function defaultOptions(): Required<RemarkVimeoEmbedOptions> {
  return {
    responsive: true,
    width: 640,
    height: 360,
    aspectRatio: 16 / 9,
    className: "remark-vimeo-embed",
    allow: "autoplay; fullscreen;",
  };
}

export function extractVimeoId(url: string): string | null {
  try {
    const trimmed = url.trim();
    if (!trimmed) return null;

    const normalized = /^(?:www\.|player\.)?vimeo\.com\//i.test(trimmed)
      ? `https://${trimmed}`
      : trimmed;

    const parsed = new URL(normalized);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
      return null;
    }

    const host = parsed.hostname.toLowerCase();
    const path = parsed.pathname;

    // Capture explicit Vimeo URL forms only:
    // - https://player.vimeo.com/video/12345678
    if (host === "player.vimeo.com") {
      const m = path.match(/^\/video\/(\d+)(?:\/|$)/);
      return m ? m[1] : null;
    }

    // - https://vimeo.com/12345678
    // - https://vimeo.com/12345678/abcdef1234
    // - https://vimeo.com/channels/staffpicks/12345678
    // - https://vimeo.com/groups/shortfilms/videos/12345678
    // - https://vimeo.com/album/3953262/video/12345678
    // - https://vimeo.com/showcase/3953262/video/12345678
    // - https://vimeo.com/manage/videos/12345678
    // - https://vimeo.com/ondemand/name/12345678
    if (host === "vimeo.com" || host === "www.vimeo.com") {
      const m = path.match(
        /^\/(?:(?:channels\/[^/]+|groups\/[^/]+\/videos|album\/\d+\/video|showcase\/\d+\/video|manage\/videos|ondemand\/[^/]+)\/)?(\d+)(?:\/[a-f0-9]+)?\/?$/i,
      );
      return m ? m[1] : null;
    }

    return null;
  } catch {
    return null;
  }
}
export const remarkVimeoEmbed: Plugin<[RemarkVimeoEmbedOptions?], Root> = (
  userOptions,
) => {
  const opts = { ...defaultOptions(), ...userOptions };

  return (tree) => {
    visit(tree, function (node, index, parent) {
      if (!parent || typeof index !== "number") return;
      if (node.type !== "paragraph") return;
      if (!("children" in node) || !Array.isArray(node.children)) return;

      const paragraph = node as Paragraph;
      if (paragraph.children.length !== 1) return;

      const child = paragraph.children[0];
      let url: string | null = null;

      if (child.type === "link") {
        const link = child as Link;
        if (link.url) {
          url = link.url;
        }
      } else if (child.type === "text") {
        const text = child as Text;
        if (!/\s/.test(text.value)) {
          url = text.value.trim();
        }
      }
      if (!url) return;

      const id = extractVimeoId(url);

      if (!id) return;

      const src = `https://player.vimeo.com/video/${id}`;

      // Prepare iframe properties
      const iframeProps: Record<string, unknown> = {
        src,
        title: `Vimeo video ${id}`,
        allow: opts.allow,
        allowFullScreen: true,
        frameBorder: 0,
      };

      let replacement: Paragraph | undefined;

      if (opts.responsive) {
        const paddingTop = (1 / opts.aspectRatio) * 100 + "%";
        replacement = {
          type: "paragraph",
          data: {
            hName: "div",
            hProperties: {
              className: opts.className,
              style: `position:relative;padding-top:${paddingTop};height:0;overflow:hidden;`,
            },
            hChildren: [
              {
                type: "element",
                tagName: "iframe",
                properties: {
                  ...iframeProps,
                  style:
                    "position:absolute;top:0;left:0;width:100%;height:100%;border:0;",
                },
                children: [],
              },
            ],
          },
          children: [],
        };
        parent.children.splice(index, 1, replacement);
      } else {
        replacement = {
          type: "paragraph",
          data: {
            hName: "iframe",
            hProperties: {
              ...iframeProps,
              width: opts.width,
              height: opts.height,
            },
          },
          children: [],
        };
        parent.children.splice(index, 1, replacement);
      }
    });
  };
};

export default remarkVimeoEmbed;
