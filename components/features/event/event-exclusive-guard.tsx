"use client";

import { useAuth } from "@clerk/nextjs";
import { zodResolver } from "@hookform/resolvers/zod";
import { useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { Loader2, Lock } from "lucide-react";
import { useTranslations } from "next-intl";
import { useEffect, useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { EventImage } from "./event-image";
import { EventPasswordProvider } from "@/components/providers/event-password-provider";
import { useActiveAccount } from "@/components/providers/active-account-provider";
import { Form } from "@/components/shadcn/form";
import { ButtonWithChildren } from "@/components/widgets/buttons/button-with-children";
import { FormFieldInputString } from "@/components/widgets/form/form-field-input-string";
import Heading from "@/components/widgets/texts/heading";
import Text from "@/components/widgets/texts/text";
import { useToast } from "@/hooks/use-toast";
import {
  clearBrowserEventAuth,
  fetchUnlockedEvent,
  setBrowserEventAuth,
} from "@/lib/queries/event";
import { eventUserRoles } from "@/lib/queries/event-users";
import { userInfoOptions } from "@/lib/queries/user";
import { captureException } from "@/lib/report";
import { zenaoClient } from "@/lib/zenao-client";
import {
  eventProtectionFormSchema,
  EventProtectionFormSchemaType,
} from "@/types/schemas";

type ExclusiveEventGuardProps = {
  eventId: string;
  title: string;
  imageUri: string;
  exclusive?: boolean;
  children?: React.ReactNode;
};

export function ExclusiveEventGuard({
  eventId,
  title,
  imageUri,
  children,
  exclusive,
}: ExclusiveEventGuardProps) {
  // Fast path for public events: render children directly on SSR and client
  // without waiting for Clerk `isLoaded`, preserving SSR HTML and JSON-LD.
  if (!exclusive) {
    return (
      <EventPasswordProvider password="" eventId={eventId}>
        {children}
      </EventPasswordProvider>
    );
  }

  return (
    <GuardedEventGate eventId={eventId} title={title} imageUri={imageUri}>
      {children}
    </GuardedEventGate>
  );
}

function GuardedEventGate({
  eventId,
  title,
  imageUri,
  children,
}: Omit<ExclusiveEventGuardProps, "exclusive">) {
  const { getToken, userId, isLoaded } = useAuth();
  const { activeAccount } = useActiveAccount();
  const teamId = activeAccount?.type === "team" ? activeAccount.id : undefined;
  const queryClient = useQueryClient();
  const { data: info } = useSuspenseQuery(userInfoOptions(getToken, userId));
  const userProfileId = info?.userId;
  const { data: personalRoles } = useSuspenseQuery(
    eventUserRoles(eventId, userProfileId, { getToken, teamId: null }),
  );
  const { data: teamRoles } = useSuspenseQuery(
    eventUserRoles(eventId, teamId, { getToken, teamId }),
  );

  const [isPending, setIsPending] = useState(false);
  const hasTeamRole = useMemo(
    () => Boolean(teamId && teamRoles.length > 0),
    [teamId, teamRoles],
  );
  const hasPersonalRole = useMemo(
    () => personalRoles.length > 0,
    [personalRoles],
  );
  const isMember = hasTeamRole || hasPersonalRole;
  // Pass `null` rather than `undefined` when falling back to personal roles so
  // `buildQueryHeaders` does not re-attach an unrelated active team cookie.
  const memberTeamId = hasTeamRole ? teamId : null;
  const [canAccess, setCanAccess] = useState<boolean>(false);
  const [memberUnlocked, setMemberUnlocked] = useState<boolean>(false);

  const t = useTranslations("event-protection-guard");
  const tImages = useTranslations("images");
  const form = useForm<EventProtectionFormSchemaType>({
    mode: "all",
    resolver: zodResolver(eventProtectionFormSchema),
    defaultValues: {
      password: "",
    },
  });
  const password = form.watch("password");
  const { toast } = useToast();

  useEffect(() => {
    return () => {
      clearBrowserEventAuth(eventId);
    };
  }, [eventId]);

  useEffect(() => {
    if (!isLoaded) {
      return;
    }
    if (!isMember) {
      setMemberUnlocked(false);
      if (!canAccess) {
        clearBrowserEventAuth(eventId);
      }
      return;
    }
    let cancelled = false;
    (async () => {
      try {
        const token = await getToken();
        const unlocked = await fetchUnlockedEvent(eventId, {
          token,
          teamId: memberTeamId,
        });
        if (!cancelled) {
          setBrowserEventAuth(eventId, {
            getToken,
            teamId: memberTeamId,
          });
          queryClient.setQueryData(["event", eventId], unlocked);
          setMemberUnlocked(true);
        }
      } catch (error) {
        if (!cancelled) {
          captureException(error);
          setMemberUnlocked(true);
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [
    isLoaded,
    isMember,
    canAccess,
    eventId,
    getToken,
    memberTeamId,
    queryClient,
  ]);

  const onSubmit = async (data: EventProtectionFormSchemaType) => {
    // Call the API to check if the password is correct, then fetch unlocked event fields
    try {
      setIsPending(true);
      const res = await zenaoClient.validatePassword({
        eventId,
        password: data.password,
      });
      if (!res.valid) {
        throw new Error("Invalid password");
      }
      const unlocked = await fetchUnlockedEvent(eventId, {
        password: data.password,
      });
      setBrowserEventAuth(eventId, { password: data.password });
      queryClient.setQueryData(["event", eventId], unlocked);
      setCanAccess(true);
    } catch (error: unknown) {
      if (error instanceof Error && error.message !== "Invalid password") {
        captureException(error);
      }

      toast({
        duration: 3000,
        variant: "destructive",
        title:
          error instanceof Error && error.message === "Invalid password"
            ? t("toast-access-invalid-password")
            : t("toast-access-error"),
      });
    } finally {
      setIsPending(false);
    }
  };

  const pass = isLoaded && ((isMember && memberUnlocked) || canAccess);

  if (pass) {
    return (
      <EventPasswordProvider password={password} eventId={eventId}>
        {children}
      </EventPasswordProvider>
    );
  }

  const waitingForMemberUnlock = Boolean(
    isLoaded && isMember && !memberUnlocked,
  );

  return (
    <>
      <div className="flex flex-col gap-8 items-center justify-center w-full h-full">
        <div className="w-full max-w-[512px]">
          <EventImage
            src={imageUri}
            seed={eventId}
            posterLabel={title}
            sizes="(max-width: 768px) 100vw,
            (max-width: 1200px) 50vw,
            33vw"
            fill
            alt={title || tImages("event")}
            priority
            fetchPriority="high"
            className="rounded-xl"
          />
        </div>
        <Heading level={2} size="2xl">
          {title}
        </Heading>
        <Text className="text-center">{t("description")}</Text>

        {!isLoaded || waitingForMemberUnlock ? (
          <div className="w-full flex justify-center items-center">
            <Loader2 size={24} className="animate-spin" />
          </div>
        ) : (
          <Form {...form}>
            <form
              onSubmit={form.handleSubmit(onSubmit)}
              className="w-full flex flex-col max-w-sm mt-6 gap-4"
            >
              <FormFieldInputString
                control={form.control}
                name="password"
                label={t("password-label")}
                labelClassName="sr-only"
                placeholder={t("password-placeholder")}
                inputType="password"
              />
              <ButtonWithChildren
                type="submit"
                className="w-full rounded"
                loading={isPending}
              >
                <div className="flex items-center">
                  <Lock className="mr-2" />
                  {t("access-button")}
                </div>
              </ButtonWithChildren>
            </form>
          </Form>
        )}
      </div>
    </>
  );
}
