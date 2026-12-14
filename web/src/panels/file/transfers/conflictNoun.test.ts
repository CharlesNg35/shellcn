import { describe, expect, it } from "vitest";
import { conflictNounOf } from "./useTransferFeedback";

describe("conflictNounOf", () => {
  it("names one clash in the singular and several in the plural", () => {
    expect(conflictNounOf([{ isDir: false }]).label).toBe("file");
    expect(conflictNounOf([{}, {}]).label).toBe("files");
    expect(conflictNounOf([{ isDir: true }]).label).toBe("folder");
    expect(conflictNounOf([{ isDir: true }, { isDir: true }]).label).toBe(
      "folders",
    );
    expect(conflictNounOf([{ isDir: true }, {}]).label).toBe("items");
  });
});
