import Link from "next/link";
import { ExternalLink, MapPin } from "lucide-react";
import Heading from "../../widgets/texts/heading";
import { EventFormSchemaType } from "@/types/schemas";
import { Skeleton } from "@/components/shadcn/skeleton";

function isSafeHttpUrl(raw: string): boolean {
  try {
    const parsed = new URL(raw);
    return parsed.protocol === "https:" || parsed.protocol === "http:";
  } catch {
    return false;
  }
}

export function EventLocationSection({
  location,
}: {
  location: EventFormSchemaType["location"];
}) {
  const iconSize = 22;

  return (
    <div className="flex flex-col">
      <div className="flex flex-row gap-4 items-center mb-2">
        <div className="w-[22px] h-[22px]">
          <MapPin width={iconSize} height={iconSize} />
        </div>
        {location.kind === "virtual" ? (
          isSafeHttpUrl(location.location) ? (
            <Link
              href={location.location}
              target="_blank"
              rel="noopener noreferrer"
            >
              <Heading
                level={2}
                size="lg"
                className="hover:underline hover:underline-offset-1"
              >
                {location.location}
              </Heading>
            </Link>
          ) : (
            <Heading level={2} size="lg">
              {location.location}
            </Heading>
          )
        ) : location.kind === "geo" ? (
          <Link
            href={`https://www.openstreetmap.org/?mlat=${location.lat}&mlon=${location.lng}#map=17/${location.lat}/${location.lng}`}
            target="_blank"
            rel="noopener noreferrer"
          >
            <div className="flex flex-row gap-2 group">
              <Heading level={2} size="lg" className="group-hover:underline">
                {location.address}{" "}
                {location.kind === "geo" && <ExternalLink className="inline" />}
              </Heading>
            </div>
          </Link>
        ) : (
          <Heading level={2} size="lg">
            {location.address}
          </Heading>
        )}
      </div>
    </div>
  );
}

export function EventLocationSkeleton() {
  const iconSize = 22;

  return (
    <div className="flex flex-col">
      <div className="flex flex-row gap-4 items-center mb-2">
        <div className="w-[22px] h-[22px]">
          <MapPin width={iconSize} height={iconSize} />
        </div>
        <Skeleton className="h-[1.125rem] my-[0.3125rem] w-60" />
      </div>
    </div>
  );
}

export default EventLocationSection;
