import assert from "node:assert/strict";
import {
  createProfilesBatcher,
  GnoProfile,
  MAX_PROFILES_BATCH_SIZE,
} from "./profile";

async function run() {
  // Helper simulating backend GetUsersProfile strict <= 100 ID cap
  const makeMockFetcher = (recordedBatches: string[][]) => {
    return async (ids: string[]): Promise<GnoProfile[]> => {
      assert.ok(
        ids.length > 0 && ids.length <= MAX_PROFILES_BATCH_SIZE,
        `expected batch size in 1..${MAX_PROFILES_BATCH_SIZE}, got ${ids.length}`,
      );
      assert.equal(
        new Set(ids).size,
        ids.length,
        "batch IDs must be deduplicated before calling getUsersProfile",
      );
      recordedBatches.push([...ids]);
      return ids.map((userId) => ({
        userId,
        displayName: `User ${userId}`,
        bio: "",
        avatarUri: "",
        isTeam: false,
      }));
    };
  };

  // 1. 101 unique profile IDs split cleanly into [100, 1] chunks and all resolve
  {
    const batches: string[][] = [];
    const batcher = createProfilesBatcher(makeMockFetcher(batches));
    const ids = Array.from({ length: 101 }, (_, i) => `user-${i + 1}`);

    const resolved = await Promise.all(ids.map((id) => batcher.fetch(id)));

    assert.equal(resolved.length, 101);
    assert.deepEqual(
      batches.map((b) => b.length),
      [100, 1],
    );
    for (let i = 0; i < ids.length; i++) {
      assert.equal(resolved[i]?.userId, ids[i]);
      assert.equal(resolved[i]?.displayName, `User ${ids[i]}`);
    }
  }

  // 2. 250 unique profile IDs split cleanly into [100, 100, 50] chunks and all resolve
  {
    const batches: string[][] = [];
    const batcher = createProfilesBatcher(makeMockFetcher(batches));
    const ids = Array.from({ length: 250 }, (_, i) => `participant-${i + 1}`);

    const resolved = await Promise.all(ids.map((id) => batcher.fetch(id)));

    assert.equal(resolved.length, 250);
    assert.deepEqual(
      batches.map((b) => b.length),
      [100, 100, 50],
    );
    for (let i = 0; i < ids.length; i++) {
      assert.equal(resolved[i]?.userId, ids[i]);
      assert.equal(resolved[i]?.displayName, `User ${ids[i]}`);
    }
  }

  // 3. Duplicate IDs within a burst are deduplicated so redundant IDs do not inflate batch size
  {
    const batches: string[][] = [];
    const batcher = createProfilesBatcher(makeMockFetcher(batches));
    const ids = [
      ...Array.from({ length: 60 }, (_, i) => `dup-${i + 1}`),
      ...Array.from({ length: 60 }, (_, i) => `dup-${i + 1}`),
    ];

    const resolved = await Promise.all(ids.map((id) => batcher.fetch(id)));

    assert.equal(resolved.length, 120);
    assert.equal(batches.length, 1);
    assert.equal(batches[0].length, 60);
    for (let i = 0; i < ids.length; i++) {
      assert.equal(resolved[i]?.userId, ids[i]);
    }
  }

  console.log("profile-batch-spec: all assertions passed");
}

void run().catch((err) => {
  console.error(err);
  process.exit(1);
});
