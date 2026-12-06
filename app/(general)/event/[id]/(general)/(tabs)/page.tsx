import { notFound } from "next/navigation";
import { eventOptions } from "@/lib/queries/event";
import { getQueryClient } from "@/lib/get-query-client";
import { MarkdownPreview } from "@/components/widgets/markdown-preview";
import { isValidUint64Id } from "@/lib/route-id";

type Props = {
  params: Promise<{ id: string }>;
};

export default async function DescriptionPage({ params }: Props) {
  const { id } = await params;

  if (!isValidUint64Id(id)) {
    notFound();
  }

  const queryClient = getQueryClient();

  let data;

  try {
    data = await queryClient.fetchQuery(eventOptions(id));
  } catch {
    notFound();
  }

  return <MarkdownPreview markdownString={data.description} />;
}
