import { queryOptions } from "@tanstack/react-query";
import {
  create as createBatcher,
  windowedFiniteBatchScheduler,
  keyResolver,
} from "@yornaath/batshit";
import { withSpan } from "../tracer";
import { zenaoClient } from "../zenao-client";

export const MAX_PROFILES_BATCH_SIZE = 100;

export type GnoProfile = {
  userId: string;
  displayName: string;
  bio: string;
  avatarUri: string;
  isTeam: boolean;
};

export type UserProfile = Omit<GnoProfile, "userId">;

export function createProfilesBatcher(
  fetchProfiles: (ids: string[]) => Promise<GnoProfile[]>,
) {
  return createBatcher({
    fetcher: async (userIds: string[]) => {
      const uniqueIds = Array.from(new Set(userIds.filter(Boolean)));
      if (uniqueIds.length === 0) {
        return [];
      }

      const chunks: string[][] = [];
      for (let i = 0; i < uniqueIds.length; i += MAX_PROFILES_BATCH_SIZE) {
        chunks.push(uniqueIds.slice(i, i + MAX_PROFILES_BATCH_SIZE));
      }

      const results = await Promise.all(
        chunks.map((chunk) => fetchProfiles(chunk)),
      );
      return results.flat();
    },
    // when we call profiles.fetch, this will resolve the correct user using the field `userId`
    resolver: keyResolver("userId"),
    // batch calls within 10ms, flushing immediately at the backend 100-ID cap
    scheduler: windowedFiniteBatchScheduler({
      windowMs: 10,
      maxBatchSize: MAX_PROFILES_BATCH_SIZE,
    }),
  });
}

export const profileOptions = (userId: string | null | undefined) => {
  return queryOptions<UserProfile | null>({
    queryKey: ["profile", userId],
    queryFn: async () => {
      if (!userId) {
        return null;
      }

      const profile = await profiles.fetch(userId);

      return profile;
    },
  });
};

export const profiles = createProfilesBatcher(async (userIds) => {
  return withSpan(`query:backend:profiles:${userIds.join(",")}`, async () => {
    const res = await zenaoClient.getUsersProfile({
      ids: userIds,
    });
    return res.profiles;
  });
});
