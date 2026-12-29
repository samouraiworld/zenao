import { queryOptions } from "@tanstack/react-query";
import { z } from "zod";
import { withSpan } from "../tracer";
import { zenaoClient } from "../zenao-client";
import { buildQueryHeaders } from "./build-query-headers";
import { EventQueryAuthOpts, getBrowserEventAuth } from "./event-auth";

export const DEFAULT_EVENT_PARTICIPANTS_LIMIT = 20;

const eventUserRolesEnum = z.enum(["organizer", "participant", "gatekeeper"]);

export type EventUserRole = z.infer<typeof eventUserRolesEnum>;

export const eventGetUserRolesSchema = z.array(eventUserRolesEnum);

async function resolveRoleAuth(
  eventId: string,
  opts?: EventQueryAuthOpts,
): Promise<{
  headers?: HeadersInit;
  password: string;
}> {
  const stored = getBrowserEventAuth(eventId);
  const password = opts?.password || stored?.password || "";

  let token: string | null = null;
  let teamId: string | null | undefined = opts?.teamId;
  if (opts?.token !== undefined) {
    token = opts.token;
  } else if (typeof opts?.getToken === "function") {
    token = await opts.getToken();
  } else if (typeof stored?.getToken === "function") {
    token = await stored.getToken();
  }
  if (teamId === undefined && stored && "teamId" in stored) {
    teamId = stored.teamId;
  }

  return {
    headers: token ? buildQueryHeaders(token, teamId) : undefined,
    password,
  };
}

export const eventUserRoles = (
  eventId: string | null | undefined,
  userId: string | null | undefined,
  opts?: EventQueryAuthOpts,
) =>
  queryOptions({
    queryKey: ["eventUserRoles", eventId, userId],
    queryFn: async () => {
      if (!eventId || !userId) {
        return [];
      }

      return withSpan(
        `query:backend:event:${eventId}:user-roles:${userId}`,
        async () => {
          const { headers, password } = await resolveRoleAuth(eventId, opts);
          const res = await zenaoClient.entityRoles(
            {
              org: {
                entityType: "event",
                entityId: eventId,
              },
              entity: {
                entityType: "user",
                entityId: userId,
              },
              password,
            },
            { headers },
          );
          const roles = res.roles;

          return eventGetUserRolesSchema.parse(roles);
        },
      );
    },
  });

export const eventUsersWithRole = (
  eventId: string | null | undefined,
  role: EventUserRole | null | undefined,
  opts?: EventQueryAuthOpts,
) =>
  queryOptions({
    queryKey: ["eventUsersWithRole", eventId, role],
    queryFn: async () => {
      if (!eventId || !role) {
        return [];
      }

      return withSpan(
        `query:backend:event:${eventId}:users-with-role:${role}`,
        async () => {
          const { headers, password } = await resolveRoleAuth(eventId, opts);
          const res = await zenaoClient.entitiesWithRoles(
            {
              org: {
                entityType: "event",
                entityId: eventId,
              },
              roles: [role],
              password,
            },
            { headers },
          );
          const userIds = res.entitiesWithRoles.map((u) => u.entityId);
          return z.string().array().parse(userIds);
        },
      );
    },
  });
