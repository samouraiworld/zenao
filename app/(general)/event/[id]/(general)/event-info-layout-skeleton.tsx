import { useTranslations } from "next-intl";
import { Calendar } from "lucide-react";
import { AspectRatio } from "@/components/shadcn/aspect-ratio";
import { Skeleton } from "@/components/shadcn/skeleton";
import Text from "@/components/widgets/texts/text";
import { EventLocationSkeleton } from "@/components/features/event/event-location-section";
import { EventSection } from "@/components/features/event/event-section";
import { UserAvatarWithNameSkeleton } from "@/components/features/user/user";

const iconSize = 20;

export function EventInfoLayoutSkeleton() {
  const t = useTranslations("event");

  return (
    <div className="flex w-full flex-col gap-8">
      <div className="grid grid-cols-1 items-start gap-8 lg:grid-cols-12 lg:gap-10">
        <div className="lg:col-span-5 lg:col-start-1 lg:row-start-1">
          <AspectRatio ratio={16 / 9} className="overflow-hidden rounded-2xl">
            <Skeleton style={{ width: "100%", height: "100%" }} />
          </AspectRatio>
        </div>

        {/* Right Section */}
        <div className="flex flex-col gap-6 lg:col-span-7 lg:col-start-6 lg:row-span-2 lg:row-start-1">
          <Skeleton className="h-[2.5rem] w-60" />
          <div className="flex flex-col gap-4 rounded-2xl border border-border/70 bg-card/85 p-5">
            <div className="flex flex-row items-center gap-4">
              <Calendar width={iconSize} height={iconSize} />
              <div className="flex flex-col">
                <Skeleton className="my-[0.25rem] h-[1.25rem] w-40" />
                <div className="flex flex-row gap-1 text-sm">
                  <Skeleton className="my-[0.1875rem] h-[0.875rem] w-20" />
                  <Text variant="secondary" size="sm">
                    -
                  </Text>
                  <Skeleton className="my-[0.1875rem] h-[0.875rem] w-40" />
                </div>
              </div>
            </div>

            {/* Location */}
            <EventLocationSkeleton />
          </div>

          <Skeleton className="h-28 w-full rounded-2xl" />
        </div>

        <div className="flex flex-col gap-5 rounded-2xl border border-border/70 bg-card/85 p-5 lg:col-span-5 lg:col-start-1 lg:row-start-2">
          <EventSection title={t("hosted-by")}>
            <UserAvatarWithNameSkeleton />
          </EventSection>
        </div>
      </div>
    </div>
  );
}
