"use client";

import { useAuth } from "@clerk/nextjs";
import { useSuspenseQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { PollPostCard } from "../cards/poll-post-card";
import { useEventPassword } from "@/components/providers/event-password-provider";
import { useActiveAccount } from "@/components/providers/active-account-provider";
import { PollPostView, PollPostViewInfo } from "@/lib/social-feed";
import { pollInfo } from "@/lib/queries/social-feed";

export function PollPost({
  pollId,
  userId,
  pollPost,
  onDelete,
  onReactionChange,
  isDeleting,
  isReacting,
  canReply,
  replyHref,
  canInteract,
  isOwner,
}: {
  pollId: string;
  userId: string | null;
  pollPost: PollPostView;
  canReply?: boolean;
  replyHref?: string;
  onDelete?: (parentId?: string) => void;
  onReactionChange?: (icon: string) => void | Promise<void>;
  isDeleting?: boolean;
  isReacting?: boolean;
  isOwner?: boolean;
  canInteract?: boolean;
}) {
  const { getToken } = useAuth();
  const { activeAccount } = useActiveAccount();
  const teamId = activeAccount?.type === "team" ? activeAccount.id : null;
  const { password, eventId } = useEventPassword();
  const { data } = useSuspenseQuery(
    pollInfo(
      pollId,
      userId || "",
      teamId,
      eventId ? { eventId, getToken, password, teamId } : undefined,
    ),
  );

  const combined: PollPostViewInfo = useMemo(() => {
    return {
      ...pollPost,
      poll: data,
    };
  }, [pollPost, data]);

  return (
    <PollPostCard
      pollId={pollId}
      pollPost={combined}
      userId={userId || ""}
      onDelete={onDelete}
      onReactionChange={onReactionChange}
      isDeleting={isDeleting}
      isReacting={isReacting}
      canReply={canReply}
      replyHref={replyHref}
      canInteract={canInteract}
      isOwner={isOwner}
    />
  );
}
