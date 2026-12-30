"use client";

import {
  useSuspenseQueries,
  UseSuspenseQueryResult,
} from "@tanstack/react-query";
import Text from "../widgets/texts/text";
import { GnoProfile, profileOptions } from "@/lib/queries/profile";

const numNames = 2;

function UsersNamesPreview({ usersAddresses }: { usersAddresses: string[] }) {
  const previewAddresses = usersAddresses.slice(0, numNames);
  const users = useSuspenseQueries({
    queries: previewAddresses.map((address) => profileOptions(address)),
    combine: (results) =>
      results
        .filter(
          (elem): elem is UseSuspenseQueryResult<GnoProfile, Error> =>
            elem.isSuccess && !!elem.data,
        )
        .map((elem) => elem.data),
  });
  const remainingCount = usersAddresses.length - users.length;
  return (
    <div className="flex flex-row">
      {users.length > 0 && remainingCount > 0 ? (
        <>
          <Text size="sm" className="text-start">{`${users
            .slice(0, numNames)
            .map((user) => user.displayName)
            .join(
              ", ",
            )} and ${remainingCount} other${remainingCount === 1 ? "" : "s"}`}</Text>
        </>
      ) : (
        <Text size="sm" className="break-all">
          {users.map((user) => user?.displayName).join(", ")}
        </Text>
      )}
    </div>
  );
}

export default UsersNamesPreview;
