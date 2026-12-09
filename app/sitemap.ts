import type { MetadataRoute } from "next";
import { isPublicDiscoveryEnabled } from "@/lib/features";

export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  return [
    {
      url: "https://zenao.io",
    },
    ...(isPublicDiscoveryEnabled
      ? [
          {
            url: "https://zenao.io/discover",
          },
        ]
      : []),
  ];
}
