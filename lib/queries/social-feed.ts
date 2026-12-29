import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";
import { withSpan } from "../tracer";
import { zenaoClient } from "../zenao-client";
import { buildQueryHeaders } from "./build-query-headers";
import { getBrowserEventAuth } from "./event";
import { GetToken } from "@/lib/utils";

export const DEFAULT_FEED_POSTS_LIMIT = 30;
export const DEFAULT_FEED_POSTS_COMMENTS_LIMIT = 10;

export type SocialFeedAuthOpts = {
  eventId?: string;
  token?: string | null;
  getToken?: GetToken;
  teamId?: string | null;
  password?: string;
};

async function resolveSocialFeedAuth(
  eventId: string | undefined,
  teamId: string | null | undefined,
  auth?: SocialFeedAuthOpts,
): Promise<{ headers: HeadersInit; password: string }> {
  const effectiveEventId = auth?.eventId ?? eventId;
  const stored =
    typeof window !== "undefined" && effectiveEventId
      ? getBrowserEventAuth(effectiveEventId)
      : undefined;
  const password = auth?.password || stored?.password || "";

  let token: string | null = null;
  let effectiveTeamId: string | null | undefined =
    auth?.teamId !== undefined ? auth.teamId : teamId;
  if (auth?.token !== undefined) {
    token = auth.token;
  } else if (typeof stored?.getToken === "function") {
    token = await stored.getToken();
    effectiveTeamId = stored.teamId;
  } else if (typeof auth?.getToken === "function") {
    token = await auth.getToken();
  }

  return {
    headers: buildQueryHeaders(token, effectiveTeamId),
    password,
  };
}

export const feedPost = (
  postId: string,
  userId: string,
  teamId?: string | null,
  auth?: SocialFeedAuthOpts,
) =>
  queryOptions({
    queryKey: ["feedPost", postId, userId],
    queryFn: async () => {
      return withSpan(
        `query:backend:post:${postId}:main:${userId}`,
        async () => {
          const { headers, password } = await resolveSocialFeedAuth(
            auth?.eventId,
            teamId,
            auth,
          );
          const res = await zenaoClient.getPost(
            {
              postId,
              userId,
              password,
            },
            { headers },
          );
          if (res.post == null) {
            throw new Error("post not found");
          }
          return res.post;
        },
      );
    },
  });

export const feedPosts = (
  feedId: string,
  limit: number,
  tags: string,
  userId: string,
  teamId?: string | null,
  auth?: SocialFeedAuthOpts,
) =>
  infiniteQueryOptions({
    queryKey: ["feedPosts", feedId, tags, userId],
    queryFn: async ({ pageParam = 0 }) => {
      return withSpan(
        `query:backend:feed:${feedId}:posts:${tags}:${userId}`,
        async () => {
          const parts = feedId.split(":");
          const orgType = parts[0]; // "event" or "community"
          const orgId = parts[1];
          const inferredEventId = orgType === "event" ? orgId : undefined;
          const { headers, password } = await resolveSocialFeedAuth(
            inferredEventId,
            teamId,
            auth,
          );

          const res = await zenaoClient.getFeedPosts(
            {
              org: {
                entityType: orgType,
                entityId: orgId,
              },
              offset: pageParam * limit,
              limit,
              tags: tags ? tags.split(",") : [],
              userId,
              password,
            },
            { headers },
          );
          return res.posts;
        },
      );
    },
    initialPageParam: 0,
    getNextPageParam: (lastPage, pages) => {
      if (lastPage.length < limit) {
        return undefined;
      }
      return pages.length;
    },
  });

export const feedPostsChildren = (
  parentId: string,
  limit: number,
  tags: string,
  userId: string,
  teamId?: string | null,
  auth?: SocialFeedAuthOpts,
) =>
  infiniteQueryOptions({
    queryKey: ["feedPostsChildren", parentId, tags, userId],
    queryFn: async ({ pageParam = 0 }) => {
      return withSpan(
        `query:backend:post:${parentId}:${tags}:${userId}`,
        async () => {
          const { headers, password } = await resolveSocialFeedAuth(
            auth?.eventId,
            teamId,
            auth,
          );
          const res = await zenaoClient.getChildrenPosts(
            {
              parentId,
              offset: pageParam * limit,
              limit,
              tags: tags ? tags.split(",") : [],
              userId,
              password,
            },
            { headers },
          );
          return res.posts;
        },
      );
    },
    initialPageParam: 0,
    getNextPageParam: (lastPage, pages) => {
      if (lastPage.length < limit) {
        return undefined;
      }
      return pages.length;
    },
  });

export const pollInfo = (
  pollId: string,
  userId: string,
  teamId?: string | null,
  auth?: SocialFeedAuthOpts,
) => {
  const effectiveTeamId =
    auth?.teamId !== undefined ? auth.teamId : (teamId ?? null);

  return queryOptions({
    queryKey: ["poll", pollId, userId, effectiveTeamId],
    queryFn: async () => {
      return withSpan(`query:backend:poll:${pollId}:${userId}`, async () => {
        const { headers, password } = await resolveSocialFeedAuth(
          auth?.eventId,
          teamId,
          auth,
        );
        const res = await zenaoClient.getPoll(
          {
            pollId,
            userId,
            password,
          },
          { headers },
        );
        if (res.poll == null) {
          throw new Error("poll not found");
        }
        return res.poll;
      });
    },
  });
};
