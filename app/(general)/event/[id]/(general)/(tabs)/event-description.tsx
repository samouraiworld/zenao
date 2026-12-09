"use client";

import { useAuth } from "@clerk/nextjs";
import { useSuspenseQuery } from "@tanstack/react-query";
import { MarkdownPreview } from "@/components/widgets/markdown-preview";
import { useActiveAccount } from "@/components/providers/active-account-provider";
import { useEventPassword } from "@/components/providers/event-password-provider";
import { eventOptions } from "@/lib/queries/event";

export function EventDescription({ id }: { id: string }) {
  const { getToken } = useAuth();
  const { activeAccount } = useActiveAccount();
  const { password } = useEventPassword();
  const teamId = activeAccount?.type === "team" ? activeAccount.id : undefined;
  const { data } = useSuspenseQuery(
    eventOptions(id, { password, getToken, teamId }),
  );

  return <MarkdownPreview markdownString={data.description} />;
}
