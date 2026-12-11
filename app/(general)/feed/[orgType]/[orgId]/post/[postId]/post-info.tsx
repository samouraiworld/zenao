"use client";

import { useAuth } from "@clerk/nextjs";
import { useSuspenseQuery } from "@tanstack/react-query";
import { Suspense, useEffect, useRef, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { useTranslations } from "next-intl";
import { userInfoOptions } from "@/lib/queries/user";
import { feedPost } from "@/lib/queries/social-feed";
import { eventOptions } from "@/lib/queries/event";
import { OrgType } from "@/lib/organization";
import useFeedPostEditHandler from "@/hooks/use-feed-post-edit-handler";
import useFeedPostReactionHandler from "@/hooks/use-feed-post-reaction-handler";
import useFeedPostDeleteHandler from "@/hooks/use-feed-post-delete-handler";
import {
  socialFeedPostFormSchema,
  SocialFeedPostFormSchemaType,
} from "@/types/schemas";
import { isPollPost, isStandardPost } from "@/lib/social-feed";
import { PostCardSkeleton } from "@/components/social-feed/cards/post-card-skeleton";
import CommentsList from "@/components/social-feed/lists/comments-list";
import Heading from "@/components/widgets/texts/heading";
import CommunityPostInfo from "@/components/features/community/community-post-info";
import EventPostInfo from "@/components/features/event/event-post-info";
import PostCommentForm from "@/components/social-feed/forms/post-comment-form";
import RoutedTabNav from "@/components/widgets/tabs/routed-tab-nav";
import { Separator } from "@/components/shadcn/separator";
import { EventInfoLayout } from "@/app/(general)/event/[id]/(general)/event-info-layout";
import CommunityInfoLayout from "@/app/(general)/community/(general)/[id]/community-info-layout";
import { useEventPassword } from "@/components/providers/event-password-provider";
import { useActiveAccount } from "@/components/providers/active-account-provider";

interface PostInfoProps {
  orgType: OrgType;
  orgId: string;
  feedId: string;
  postId: string;
}

export default function PostInfo({
  orgType,
  orgId,
  postId,
  feedId,
}: PostInfoProps) {
  if (orgType === "event") {
    return <EventPostPage eventId={orgId} postId={postId} feedId={feedId} />;
  }
  return (
    <CommunityPostPage communityId={orgId} postId={postId} feedId={feedId} />
  );
}

function EventPostTabsNav({ eventId }: { eventId: string }) {
  const t = useTranslations("event");
  return (
    <div className="w-full min-h-0">
      <RoutedTabNav
        activeValue="feed"
        items={[
          {
            value: "description",
            href: `/event/${eventId}`,
            label: t("about-event"),
          },
          {
            value: "feed",
            href: `/event/${eventId}/feed`,
            label: t("discussion"),
          },
          {
            value: "votes",
            href: `/event/${eventId}/votes`,
            label: t("votes"),
          },
        ]}
      />
      <Separator className="mb-3" />
    </div>
  );
}

function CommunityPostTabsNav({ communityId }: { communityId: string }) {
  const t = useTranslations("community");
  return (
    <div className="w-full min-h-0">
      <RoutedTabNav
        activeValue="chat"
        items={[
          {
            value: "chat",
            href: `/community/${communityId}`,
            label: t("chat"),
          },
          {
            value: "votes",
            href: `/community/${communityId}/votes`,
            label: t("votes"),
          },
          {
            value: "events",
            href: `/community/${communityId}/events`,
            label: t("events"),
          },
          {
            value: "members",
            href: `/community/${communityId}/members`,
            label: t("members"),
          },
          {
            value: "portfolio",
            href: `/community/${communityId}/portfolio`,
            label: t("portfolio"),
          },
        ]}
      />
      <Separator className="mb-3" />
    </div>
  );
}

function EventPostPage({
  eventId,
  postId,
  feedId,
}: {
  eventId: string;
  postId: string;
  feedId: string;
}) {
  const { userId, getToken } = useAuth();
  const { activeAccount } = useActiveAccount();
  const teamId = activeAccount?.type === "team" ? activeAccount.id : undefined;
  const { password } = useEventPassword();
  const { data: userInfo } = useSuspenseQuery(
    userInfoOptions(getToken, userId),
  );
  const userProfileId = userInfo?.userId || "";

  const { data: post } = useSuspenseQuery(
    feedPost(postId, userProfileId, undefined, { eventId, getToken, password }),
  );
  const { data: eventData } = useSuspenseQuery(
    eventOptions(eventId, { password, getToken, teamId }),
  );

  const [editMode, setEditMode] = useState(false);
  const tabsRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    tabsRef.current?.scrollIntoView({ block: "start" });
  }, []);

  const { onEditStandardPost, isEditing } = useFeedPostEditHandler(
    "event",
    eventId,
    feedId,
  );
  const { onReactionChange, isReacting } = useFeedPostReactionHandler(
    "event",
    eventId,
    feedId,
  );
  const { onDelete, isDeleting } = useFeedPostDeleteHandler(
    "event",
    eventId,
    feedId,
  );

  const form = useForm<SocialFeedPostFormSchemaType>({
    mode: "all",
    resolver: zodResolver(socialFeedPostFormSchema),
    defaultValues: {
      kind: "STANDARD_POST",
      content: "",
      parentPostId: post.post?.localPostId,
    },
  });

  const onEdit = async (
    postId: string,
    values: SocialFeedPostFormSchemaType,
  ) => {
    await onEditStandardPost(postId, values);
    setEditMode(false);
  };

  if (!isStandardPost(post) && !isPollPost(post)) {
    return null;
  }

  return (
    <div className="flex flex-col gap-8">
      <EventInfoLayout eventId={eventId} data={eventData} />
      <div ref={tabsRef}>
        <EventPostTabsNav eventId={eventId} />
      </div>
      <div className="flex flex-col gap-12">
        <EventPostInfo
          post={post}
          postId={postId}
          eventId={eventId}
          userId={userProfileId}
          editMode={editMode}
          onEditModeChange={setEditMode}
          onEdit={onEdit}
          isEditing={isEditing}
          onReactionChange={onReactionChange}
          isReacting={isReacting}
          onDelete={onDelete}
          isDeleting={isDeleting}
        />
        <div className="flex flex-col gap-4">
          <Heading level={2}>Comments ({post.childrenCount})</Heading>
          <PostCommentForm
            orgType="event"
            orgId={eventId}
            parentId={post.post.localPostId}
            form={form}
          />
          <div className="pl-6">
            <Suspense fallback={<PostCardSkeleton />}>
              <CommentsList
                orgType="event"
                orgId={eventId}
                parentId={post.post.localPostId.toString()}
                feedId={feedId}
              />
            </Suspense>
          </div>
        </div>
      </div>
    </div>
  );
}

function CommunityPostPage({
  communityId,
  postId,
  feedId,
}: {
  communityId: string;
  postId: string;
  feedId: string;
}) {
  const { userId, getToken } = useAuth();
  const { data: userInfo } = useSuspenseQuery(
    userInfoOptions(getToken, userId),
  );
  const userProfileId = userInfo?.userId || "";

  const { data: post } = useSuspenseQuery(feedPost(postId, userProfileId));

  const [editMode, setEditMode] = useState(false);
  const tabsRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    tabsRef.current?.scrollIntoView({ block: "start" });
  }, []);

  const { onEditStandardPost, isEditing } = useFeedPostEditHandler(
    "community",
    communityId,
    feedId,
  );
  const { onReactionChange, isReacting } = useFeedPostReactionHandler(
    "community",
    communityId,
    feedId,
  );
  const { onDelete, isDeleting } = useFeedPostDeleteHandler(
    "community",
    communityId,
    feedId,
  );

  const form = useForm<SocialFeedPostFormSchemaType>({
    mode: "all",
    resolver: zodResolver(socialFeedPostFormSchema),
    defaultValues: {
      kind: "STANDARD_POST",
      content: "",
      parentPostId: post.post?.localPostId,
    },
  });

  const onEdit = async (
    postId: string,
    values: SocialFeedPostFormSchemaType,
  ) => {
    await onEditStandardPost(postId, values);
    setEditMode(false);
  };

  if (!isStandardPost(post) && !isPollPost(post)) {
    return null;
  }

  return (
    <CommunityInfoLayout communityId={communityId}>
      <div className="flex flex-col gap-8">
        <div ref={tabsRef}>
          <CommunityPostTabsNav communityId={communityId} />
        </div>
        <div className="flex flex-col gap-12">
          <CommunityPostInfo
            post={post}
            postId={postId}
            communityId={communityId}
            userId={userProfileId}
            editMode={editMode}
            onEditModeChange={setEditMode}
            onEdit={onEdit}
            isEditing={isEditing}
            onReactionChange={onReactionChange}
            isReacting={isReacting}
            onDelete={onDelete}
            isDeleting={isDeleting}
          />
          <div className="flex flex-col gap-4">
            <Heading level={2}>Comments ({post.childrenCount})</Heading>
            <PostCommentForm
              orgType="community"
              orgId={communityId}
              parentId={post.post.localPostId}
              form={form}
            />
            <div className="pl-6">
              <Suspense fallback={<PostCardSkeleton />}>
                <CommentsList
                  orgType="community"
                  orgId={communityId}
                  parentId={post.post.localPostId.toString()}
                  feedId={feedId}
                />
              </Suspense>
            </div>
          </div>
        </div>
      </div>
    </CommunityInfoLayout>
  );
}
