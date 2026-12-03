import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import fs from "fs";
import path from "path";
const mockCore = {
    debug: vi.fn(),
    info: vi.fn(),
    notice: vi.fn(),
    warning: vi.fn(),
    error: vi.fn(),
    setFailed: vi.fn(),
    setOutput: vi.fn(),
    exportVariable: vi.fn(),
    setSecret: vi.fn(),
    getInput: vi.fn(),
    getBooleanInput: vi.fn(),
    getMultilineInput: vi.fn(),
    getState: vi.fn(),
    saveState: vi.fn(),
    startGroup: vi.fn(),
    endGroup: vi.fn(),
    group: vi.fn(),
    addPath: vi.fn(),
    setCommandEcho: vi.fn(),
    isDebug: vi.fn().mockReturnValue(!1),
    getIDToken: vi.fn(),
    toPlatformPath: vi.fn(),
    toPosixPath: vi.fn(),
    toWin32Path: vi.fn(),
    summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn().mockResolvedValue() },
  },
  mockGithub = { rest: { repos: { getCollaboratorPermissionLevel: vi.fn(), listCollaborators: vi.fn() }, users: { getByUsername: vi.fn() } } },
  mockContext = { actor: "test-user", repo: { owner: "test-owner", repo: "test-repo" }, eventName: "issues", payload: {} };
((global.core = mockCore),
  (global.github = mockGithub),
  (global.context = mockContext),
  describe("compute_text.cjs", () => {
    let computeTextScript, sanitizeIncomingTextFunction;
    (beforeEach(() => {
      (vi.clearAllMocks(), (mockContext.eventName = "issues"), (mockContext.payload = {}), (mockContext.actor = "test-user"), delete process.env.GH_AW_ALLOWED_DOMAINS, delete process.env.GH_AW_ALLOWED_BOTS);
      const scriptPath = path.join(process.cwd(), "compute_text.cjs");
      computeTextScript = fs.readFileSync(scriptPath, "utf8");
      const scriptWithExport = computeTextScript.replace("module.exports = { main };", "global.testSanitizeIncomingText = sanitizeIncomingText; global.testMain = main;");
      (eval(scriptWithExport), (sanitizeIncomingTextFunction = global.testSanitizeIncomingText));
    }),
      describe("sanitizeIncomingText function", () => {
        (it("should handle null and undefined inputs", () => {
          (expect(sanitizeIncomingTextFunction(null)).toBe(""), expect(sanitizeIncomingTextFunction(void 0)).toBe(""), expect(sanitizeIncomingTextFunction("")).toBe(""));
        }),
          it("should neutralize @mentions by wrapping in backticks", () => {
            const result = sanitizeIncomingTextFunction("Hello @user and @org/team");
            (expect(result).toContain("`@user`"), expect(result).toContain("`@org/team`"));
          }),
          it("should neutralize bot trigger phrases when count exceeds threshold", () => {
            const result = sanitizeIncomingTextFunction("fixes #1 closes #2 resolves #3 fixes #4 closes #5 resolves #6 fixes #7 closes #8 resolves #9 fixes #10 closes #11");
            (expect(result).not.toContain("`fixes #1`"), expect(result).toContain("`closes #11`"));
          }),
          it("should remove control characters", () => {
            const result = sanitizeIncomingTextFunction("Hello\0\bworld");
            expect(result).toBe("Helloworld");
          }),
          it("should convert XML tags to parentheses format", () => {
            const result = sanitizeIncomingTextFunction('Test <tag>content</tag> & "quotes"');
            (expect(result).toContain("(tag)content(/tag)"), expect(result).toContain("&"), expect(result).toContain('"quotes"'));
          }),
          it("should handle self-closing XML tags without whitespace", () => {
            const result = sanitizeIncomingTextFunction('Self-closing: <br/> <img src="test.jpg"/> <meta charset="utf-8"/>');
            (expect(result).toContain("<br/>"), expect(result).toContain('<img src="test.jpg"/>'), expect(result).toContain('(meta charset="utf-8"/)'));
          }),
          it("should handle self-closing XML tags with whitespace", () => {
            const result = sanitizeIncomingTextFunction('With spaces: <br /> <img src="test.jpg" /> <meta charset="utf-8" />');
            (expect(result).toContain("<br />"), expect(result).toContain('<img src="test.jpg" />'), expect(result).toContain('(meta charset="utf-8" /)'));
          }),
          it("should handle XML tags with various whitespace patterns", () => {
            const result = sanitizeIncomingTextFunction('Various: <div\tclass="test">content</div> <span\n  id="test">text</span>');
            (expect(result).toContain('(div\tclass="test")content(/div)'), expect(result).toContain('<span\n  id="test">text</span>'));
          }),
          it("should redact non-https protocols", () => {
            const result = sanitizeIncomingTextFunction("Visit http://example.com or ftp://files.com");
            (expect(result).toContain("/redacted"), expect(result).not.toContain("http://example.com"));
          }),
          it("should allow github.com domains", () => {
            const result = sanitizeIncomingTextFunction("Visit https://github.com/user/repo");
            expect(result).toContain("https://github.com/user/repo");
          }),
          it("should redact unknown domains", () => {
            const result = sanitizeIncomingTextFunction("Visit https://evil.com/malware");
            (expect(result).toContain("/redacted"), expect(result).not.toContain("https://evil.com"));
          }),
          it("should truncate long content", () => {
            const longContent = "a".repeat(6e5),
              result = sanitizeIncomingTextFunction(longContent);
            (expect(result.length).toBeLessThan(6e5), expect(result).toContain("[Content truncated due to length]"));
          }),
          it("should truncate too many lines", () => {
            const manyLines = Array(7e4).fill("line").join("\n"),
              result = sanitizeIncomingTextFunction(manyLines);
            (expect(result.split("\n").length).toBeLessThan(7e4), expect(result).toContain("[Content truncated due to line count]"));
          }),
          it("should remove ANSI escape sequences", () => {
            const result = sanitizeIncomingTextFunction("Hello [31mred[0m world");
            (expect(result).toMatch(/Hello.*red.*world/), expect(result).not.toMatch(/\u001b\[/));
          }),
          it("should respect custom allowed domains", () => {
            process.env.GH_AW_ALLOWED_DOMAINS = "example.com,trusted.org";
            const result = sanitizeIncomingTextFunction("Visit https://example.com and https://trusted.org and https://evil.com");
            (expect(result).toContain("https://example.com"), expect(result).toContain("https://trusted.org"), expect(result).toContain("/redacted"));
          }));

        describe("centralized command bot authorization", () => {
          const repository = { id: 123, fork: false };
          const repoDetails = { id: 123, full_name: "test-owner/test-repo" };
          const pr = { head: { repo: { ...repoDetails } }, base: { repo: { ...repoDetails } }, issue_url: "https://api.github.com/repos/test-owner/test-repo/issues/7", url: "https://api.github.com/repos/test-owner/test-repo/pulls/7" };
          const events = [
            ["issue_comment", "issues", "getComment", "issue_url", "issues"],
            ["pull_request_review_comment", "pulls", "getReviewComment", "pull_request_url", "pulls"],
            ["pull_request_review", "pulls", "getReview", "pull_request_url", "pulls"],
          ];
          let aw;

          beforeEach(() => {
            vi.clearAllMocks();
            process.env.GH_AW_ALLOWED_BOTS = "my-app";
            mockContext.actor = "github-actions[bot]";
            mockContext.eventName = "workflow_dispatch";
            mockContext.payload = { repository: { ...repository }, sender: { type: "Bot", login: "github-actions[bot]" }, inputs: {} };
            aw = { repo: "test-owner/test-repo", command_name: "plan", actor: "my-app", item_type: "pull_request", item_number: "7", comment_id: "42" };
            mockGithub.rest.repos.getCollaboratorPermissionLevel.mockResolvedValue({ data: { permission: "none" } });
            mockGithub.rest.pulls = { get: vi.fn().mockResolvedValue({ data: { ...pr } }) };
            mockGithub.rest.issues = {};
          });
          afterEach(() => {
            delete process.env.GH_AW_ALLOWED_BOTS;
          });

          async function run(event, mutate = () => {}) {
            const [eventType, group, method, urlField, collection] = event;
            aw.event_type = eventType;
            const item = { body: "/plan keep @user", user: { type: "Bot", login: "my-app[bot]" }, [urlField]: `https://api.github.com/repos/test-owner/test-repo/${collection}/7` };
            mockGithub.rest[group][method] = vi.fn().mockResolvedValue({ data: item });
            mutate(item);
            mockContext.payload.inputs.aw_context = JSON.stringify(aw);
            await require("./compute_text.cjs").main();
            return mockGithub.rest[group][method];
          }

          it.each(events)("retains sanitized %s command for an API-verified bot with no collaborator permission", async (...event) => {
            const lookup = await run(event);
            expect(lookup).toHaveBeenCalledTimes(1);
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "/plan keep `@user`");
            expect(mockCore.setOutput).toHaveBeenCalledWith("body", "/plan keep `@user`");
            expect(mockCore.setOutput).toHaveBeenCalledWith("title", "");
          });

          it.each(events)("accepts an enterprise API parent URL for %s", async (...event) => {
            const parentUrl = `https://github.enterprise.example/api/v3/repos/test-owner/test-repo/${event[4]}/7`;
            mockGithub.rest.pulls.get.mockResolvedValue({ data: { ...pr, [event[0] === "issue_comment" ? "issue_url" : "url"]: parentUrl } });
            await run(event, item => {
              item[event[3]] = parentUrl;
            });
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "/plan keep `@user`");
            expect(mockCore.setOutput).toHaveBeenCalledWith("body", "/plan keep `@user`");
          });

          it.each(events)("rejects %s when authorship or PR binding is invalid", async (...event) => {
            for (const change of [
              item => {
                item.user.login = "other[bot]";
              },
              item => {
                item.user.type = "User";
              },
              item => {
                delete item.user;
              },
              item => {
                item[event[3]] = `https://api.github.com/repos/test-owner/test-repo/${event[4]}/8`;
              },
              item => {
                item[event[3]] = `https://unrelated.example/repos/test-owner/test-repo/${event[4]}/7`;
              },
              item => {
                delete item[event[3]];
              },
            ]) {
              mockCore.setOutput.mockClear();
              await run(event, change);
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", "");
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", "");
            }
          });

          it.each(events)("rejects %s when the API PR parent URL is missing", async (...event) => {
            const missingParent = { ...pr };
            delete missingParent[event[0] === "issue_comment" ? "issue_url" : "url"];
            mockGithub.rest.pulls.get.mockResolvedValue({ data: missingParent });
            await run(event);
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "");
          });

          it.each([
            [
              "not allowlisted",
              () => {
                process.env.GH_AW_ALLOWED_BOTS = "other";
              },
            ],
            [
              "invalid sender",
              () => {
                mockContext.payload.sender.type = "User";
              },
            ],
            [
              "wrong sender login",
              () => {
                mockContext.payload.sender.login = "other";
              },
            ],
            [
              "unknown repository",
              () => {
                delete mockContext.payload.repository.id;
              },
            ],
            [
              "forked repository",
              () => {
                mockContext.payload.repository.fork = true;
              },
            ],
            [
              "different repository",
              () => {
                aw.repo = "other/repo";
              },
            ],
            [
              "not a command",
              () => {
                delete aw.command_name;
                aw.trigger_label = "run";
              },
            ],
            [
              "invalid comment ID",
              () => {
                aw.comment_id = "42x";
              },
            ],
            [
              "invalid PR number",
              () => {
                aw.item_number = "7x";
              },
            ],
            [
              "wrong item type",
              () => {
                aw.item_type = "issue";
              },
            ],
            [
              "release input",
              () => {
                mockContext.payload.inputs.release_id = "1";
              },
            ],
            [
              "different PR repository ID",
              () => {
                mockGithub.rest.pulls.get.mockResolvedValue({ data: { head: { repo: { ...repoDetails, id: 456 } }, base: { repo: repoDetails } } });
              },
            ],
            [
              "fork PR",
              () => {
                mockGithub.rest.pulls.get.mockResolvedValue({ data: { head: { repo: { ...repoDetails, full_name: "other/fork" } }, base: { repo: repoDetails } } });
              },
            ],
            [
              "unavailable PR",
              () => {
                mockGithub.rest.pulls.get.mockRejectedValue(new Error("unavailable"));
              },
            ],
            [
              "unavailable comment",
              () => {
                mockGithub.rest.issues.getComment.mockRejectedValue(new Error("unavailable"));
              },
            ],
          ])("fails closed for %s", async (_label, change) => {
            await run(events[0], change);
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "");
            expect(mockCore.setOutput).toHaveBeenCalledWith("body", "");
          });

          it("fails closed on a centralized permission lookup error with an unverified author", async () => {
            mockGithub.rest.repos.getCollaboratorPermissionLevel.mockRejectedValue(new Error("unavailable"));
            await run(events[0], item => {
              item.user.login = "other[bot]";
            });
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "");
          });

          it("accepts a verified bot if the collaborator lookup fails", async () => {
            mockGithub.rest.repos.getCollaboratorPermissionLevel.mockRejectedValue(new Error("unavailable"));
            await run(events[0]);
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "/plan keep `@user`");
          });

          it("still authorizes an independently writable actor without the bot exception", async () => {
            mockGithub.rest.repos.getCollaboratorPermissionLevel.mockResolvedValue({ data: { permission: "write" } });
            await run(events[0], item => {
              item.user.login = "other[bot]";
            });
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "/plan keep `@user`");
          });

          it("keeps normal authorisation for unsupported routed events", async () => {
            aw.event_type = "pull_request";
            delete aw.comment_id;
            mockGithub.rest.repos.getCollaboratorPermissionLevel.mockResolvedValue({ data: { permission: "write" } });
            mockGithub.rest.pulls.get.mockResolvedValue({ data: { head: { repo: repoDetails }, base: { repo: repoDetails }, title: "PR", body: "details" } });
            mockContext.payload.inputs.aw_context = JSON.stringify(aw);
            await require("./compute_text.cjs").main();
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "PR\n\ndetails");
          });

          it("does not grant the exception to a non-centralized event", async () => {
            mockContext.actor = "my-app";
            mockContext.eventName = "issue_comment";
            mockContext.payload = { comment: { body: "/plan keep" } };
            await require("./compute_text.cjs").main();
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "");
          });
        });
      }),
      describe("main function", () => {
        let testMain;
        (beforeEach(() => {
          (mockGithub.rest.repos.getCollaboratorPermissionLevel.mockResolvedValue({ data: { permission: "admin" } }),
            mockGithub.rest.repos.listCollaborators.mockResolvedValue({
              data: [
                { login: "team-member-1", type: "User", permissions: { push: !1, admin: !1, maintain: !0 } },
                { login: "team-member-2", type: "User", permissions: { push: !1, admin: !0, maintain: !1 } },
                { login: "dependabot", type: "Bot", permissions: { push: !0, admin: !1, maintain: !1 } },
              ],
            }),
            (testMain = global.testMain));
        }),
          it("should extract text from issue payload", async () => {
            ((mockContext.eventName = "issues"),
              (mockContext.payload = { issue: { title: "Test Issue", body: "Issue description" } }),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", "Test Issue\n\nIssue description"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", "Test Issue"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", "Issue description"));
          }),
          it("should extract text from pull request payload", async () => {
            ((mockContext.eventName = "pull_request"),
              (mockContext.payload = { pull_request: { title: "Test PR", body: "PR description" } }),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", "Test PR\n\nPR description"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", "Test PR"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", "PR description"));
          }),
          it("should extract text from issue comment payload", async () => {
            ((mockContext.eventName = "issue_comment"),
              (mockContext.payload = { comment: { body: "This is a comment" } }),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", "This is a comment"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", "This is a comment"));
          }),
          it("should extract text from pull request target payload", async () => {
            ((mockContext.eventName = "pull_request_target"),
              (mockContext.payload = { pull_request: { title: "Test PR Target", body: "PR target description" } }),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", "Test PR Target\n\nPR target description"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", "Test PR Target"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", "PR target description"));
          }),
          it("should extract text from pull request review comment payload", async () => {
            ((mockContext.eventName = "pull_request_review_comment"),
              (mockContext.payload = { comment: { body: "Review comment" } }),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", "Review comment"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", "Review comment"));
          }),
          it("should extract text from pull request review payload", async () => {
            ((mockContext.eventName = "pull_request_review"),
              (mockContext.payload = { review: { body: "Review body" } }),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", "Review body"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", "Review body"));
          }),
          it("should extract text from discussion payload", async () => {
            ((mockContext.eventName = "discussion"),
              (mockContext.payload = { discussion: { title: "Test Discussion", body: "Discussion description" } }),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", "Test Discussion\n\nDiscussion description"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", "Test Discussion"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", "Discussion description"));
          }),
          it("should extract text from discussion comment payload", async () => {
            ((mockContext.eventName = "discussion_comment"),
              (mockContext.payload = { comment: { body: "Discussion comment text" } }),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", "Discussion comment text"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", "Discussion comment text"));
          }),
          it("should handle unknown event types", async () => {
            ((mockContext.eventName = "unknown_event"),
              (mockContext.payload = {}),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", ""));
          }),
          it("should deny access for non-admin/maintain users", async () => {
            (mockGithub.rest.repos.getCollaboratorPermissionLevel.mockResolvedValue({ data: { permission: "read" } }),
              (mockContext.eventName = "issues"),
              (mockContext.payload = { issue: { title: "Test Issue", body: "Issue description" } }),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", ""));
          }),
          it("should allow access for write permission users", async () => {
            (mockGithub.rest.repos.getCollaboratorPermissionLevel.mockResolvedValue({ data: { permission: "write" } }),
              (mockContext.eventName = "issues"),
              (mockContext.payload = { issue: { title: "Test Issue", body: "Issue description" } }),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", "Test Issue\n\nIssue description"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", "Test Issue"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", "Issue description"));
          }),
          it("should return empty outputs when permission check fails for non-user actors like Copilot", async () => {
            (mockGithub.rest.repos.getCollaboratorPermissionLevel.mockRejectedValue(new Error("Copilot is not a user")),
              (mockContext.actor = "Copilot"),
              (mockContext.eventName = "issues"),
              (mockContext.payload = { issue: { title: "Test Issue", body: "Issue description" } }),
              await testMain(),
              expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Permission check failed for actor 'Copilot'")),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", ""));
          }),
          it("should extract text for allowed bot actors when permission check fails", async () => {
            ((process.env.GH_AW_ALLOWED_BOTS = "Copilot,dependabot[bot]"),
              mockGithub.rest.repos.getCollaboratorPermissionLevel.mockRejectedValue(new Error("Copilot is not a user")),
              (mockContext.actor = "Copilot"),
              (mockContext.eventName = "issues"),
              (mockContext.payload = { issue: { title: "Bot Issue", body: "Bot description" }, sender: { login: "Copilot", type: "Bot" } }),
              await testMain(),
              expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Permission check failed for actor 'Copilot'")),
              expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("allowed bots list")),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", "Bot Issue\n\nBot description"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", "Bot Issue"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", "Bot description"));
          }),
          it("should not treat a User account matching an allowed bot name as having write access", async () => {
            ((process.env.GH_AW_ALLOWED_BOTS = "my-app[bot]"),
              mockGithub.rest.repos.getCollaboratorPermissionLevel.mockRejectedValue(new Error("lookup failed")),
              (mockContext.actor = "my-app"),
              (mockContext.eventName = "issues"),
              (mockContext.payload = { issue: { title: "Issue", body: "Body" }, sender: { login: "my-app", type: "User" } }),
              await testMain(),
              expect(mockCore.info).toHaveBeenCalledWith("Actor 'my-app' matched the allowed bots list but is not a Bot account"),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", ""));
          }),
          it("should sanitize extracted text before output", async () => {
            ((mockContext.eventName = "issues"), (mockContext.payload = { issue: { title: "Test @user fixes #123", body: "Visit https://evil.com" } }), await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            (expect(outputCall[1]).toContain("`@user`"), expect(outputCall[1]).toContain("fixes #123"), expect(outputCall[1]).toContain("/redacted"));
          }),
          it("should log multiline content safely without workflow command annotations", async () => {
            ((mockContext.eventName = "pull_request"), (mockContext.payload = { pull_request: { title: "Annotation example", body: "Before\n##[error]should not become annotation" } }), await testMain());
            const textLog = mockCore.info.mock.calls.map(call => call[0]).find(msg => msg.startsWith("text: "));
            expect(textLog).toContain("\\n##[error]");
            expect(textLog).not.toContain("\n##[error]");
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "Annotation example\n\nBefore\n##[error]should not become annotation");
          }),
          it("should handle missing title and body gracefully", async () => {
            ((mockContext.eventName = "issues"),
              (mockContext.payload = { issue: {} }),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", ""));
          }),
          it("should handle null values in payload", async () => {
            ((mockContext.eventName = "issue_comment"),
              (mockContext.payload = { comment: { body: null } }),
              await testMain(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("title", ""),
              expect(mockCore.setOutput).toHaveBeenCalledWith("body", ""));
          }),
          it("should neutralize all mentions including issue author", async () => {
            ((mockContext.eventName = "issues"), (mockContext.payload = { issue: { title: "Test Issue by @issueAuthor", body: "Body mentioning @issueAuthor and @other", user: { login: "issueAuthor" } } }), await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            (expect(outputCall[1]).toContain("`@issueAuthor`"), expect(outputCall[1]).toContain("`@other`"));
          }),
          it("should neutralize all mentions including PR author", async () => {
            ((mockContext.eventName = "pull_request"), (mockContext.payload = { pull_request: { title: "PR by @prAuthor", body: "Mentioning @prAuthor", user: { login: "prAuthor" } } }), await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            expect(outputCall[1]).toContain("`@prAuthor`");
          }),
          it("should neutralize all mentions including comment author", async () => {
            ((mockContext.eventName = "issue_comment"), (mockContext.payload = { comment: { body: "Comment by @commentAuthor mentioning @commentAuthor", user: { login: "commentAuthor" } } }), await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            expect(outputCall[1]).toContain("`@commentAuthor`");
          }),
          it("should neutralize all mentions including discussion author", async () => {
            ((mockContext.eventName = "discussion"), (mockContext.payload = { discussion: { title: "Discussion by @discussionAuthor", body: "Body with @discussionAuthor", user: { login: "discussionAuthor" } } }), await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            expect(outputCall[1]).toContain("`@discussionAuthor`");
          }),
          it("should neutralize all mentions including release author", async () => {
            ((mockContext.eventName = "release"), (mockContext.payload = { release: { name: "Release by @releaseAuthor", body: "Notes mentioning @releaseAuthor", author: { login: "releaseAuthor" } } }), await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            expect(outputCall[1]).toContain("`@releaseAuthor`");
          }),
          it("should neutralize all mentions regardless of case", async () => {
            ((mockContext.eventName = "issues"), (mockContext.payload = { issue: { title: "Test @AUTHOR", body: "Body with @author", user: { login: "Author" } } }), await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            (expect(outputCall[1]).toContain("`@AUTHOR`"), expect(outputCall[1]).toContain("`@author`"));
          }),
          it("should neutralize all mentions including comment and issue authors", async () => {
            ((mockContext.eventName = "issue_comment"),
              (mockContext.payload = { comment: { body: "Mentioning @commentAuthor and @issueAuthor and @other", user: { login: "commentAuthor" } }, issue: { user: { login: "issueAuthor" } } }),
              await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            (expect(outputCall[1]).toContain("`@commentAuthor`"), expect(outputCall[1]).toContain("`@issueAuthor`"), expect(outputCall[1]).toContain("`@other`"));
          }),
          it("should neutralize all mentions including review comment and PR authors", async () => {
            ((mockContext.eventName = "pull_request_review_comment"),
              (mockContext.payload = { comment: { body: "Mentioning @reviewCommentAuthor and @prAuthor and @other", user: { login: "reviewCommentAuthor" } }, pull_request: { user: { login: "prAuthor" } } }),
              await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            (expect(outputCall[1]).toContain("`@reviewCommentAuthor`"), expect(outputCall[1]).toContain("`@prAuthor`"), expect(outputCall[1]).toContain("`@other`"));
          }),
          it("should neutralize all mentions including review and PR authors", async () => {
            ((mockContext.eventName = "pull_request_review"),
              (mockContext.payload = { review: { body: "Mentioning @reviewAuthor and @prAuthor and @other", user: { login: "reviewAuthor" } }, pull_request: { user: { login: "prAuthor" } } }),
              await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            (expect(outputCall[1]).toContain("`@reviewAuthor`"), expect(outputCall[1]).toContain("`@prAuthor`"), expect(outputCall[1]).toContain("`@other`"));
          }),
          it("should neutralize all mentions including comment and discussion authors", async () => {
            ((mockContext.eventName = "discussion_comment"),
              (mockContext.payload = { comment: { body: "Mentioning @commentAuthor and @discussionAuthor and @other", user: { login: "commentAuthor" } }, discussion: { user: { login: "discussionAuthor" } } }),
              await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            (expect(outputCall[1]).toContain("`@commentAuthor`"), expect(outputCall[1]).toContain("`@discussionAuthor`"), expect(outputCall[1]).toContain("`@other`"));
          }),
          it("should neutralize all mentions including workflow_dispatch actor", async () => {
            ((mockContext.actor = "dispatchActor"),
              (mockContext.eventName = "workflow_dispatch"),
              (mockContext.payload = { inputs: { release_id: "12345" } }),
              (mockGithub.rest.repos.getRelease = vi.fn().mockResolvedValue({ data: { name: "v1.0.0", body: "Release by @dispatchActor and @releaseAuthor and @other", author: { login: "releaseAuthor" } } })),
              await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            (expect(outputCall[1]).toContain("`@dispatchActor`"), expect(outputCall[1]).toContain("`@releaseAuthor`"), expect(outputCall[1]).toContain("`@other`"));
          }),
          it("should handle workflow_dispatch without release inputs", async () => {
            ((mockContext.actor = "dispatchActor"), (mockContext.eventName = "workflow_dispatch"), (mockContext.payload = { inputs: {} }), await testMain(), expect(mockCore.setOutput).toHaveBeenCalledWith("text", ""));
          }),
          it.each([
            ["issue_comment", "issue", "getComment", { comment_id: 42 }],
            ["pull_request_review_comment", "pull_request", "getReviewComment", { comment_id: 42 }],
            ["pull_request_review", "pull_request", "getReview", { pull_number: 7, review_id: 42 }],
          ])("fetches %s dispatch text", async (eventType, itemType, method, expectedArgs) => {
            mockContext.eventName = "workflow_dispatch";
            mockContext.payload = { inputs: { aw_context: JSON.stringify({ repo: "test-owner/test-repo", event_type: eventType, item_type: itemType, item_number: "7", comment_id: "42" }) } };
            const api = eventType === "issue_comment" ? (mockGithub.rest.issues = {}) : (mockGithub.rest.pulls = {});
            const itemUrl = eventType === "issue_comment" ? { issue_url: "https://api.github.com/repos/test-owner/test-repo/issues/7" } : { pull_request_url: "https://api.github.com/repos/test-owner/test-repo/pulls/7" };
            api[method] = vi.fn().mockResolvedValue({ data: { body: "/plan @user", ...itemUrl } });
            await testMain();
            expect(api[method]).toHaveBeenCalledWith({ owner: "test-owner", repo: "test-repo", ...expectedArgs });
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "/plan `@user`");
            expect(mockCore.setOutput).toHaveBeenCalledWith("body", "/plan `@user`");
          }),
          it("uses the propagated actor before checking centralized dispatch permissions", async () => {
            mockContext.actor = "github-actions[bot]";
            mockContext.eventName = "workflow_dispatch";
            mockContext.payload = {
              inputs: {
                aw_context: JSON.stringify({
                  repo: "test-owner/test-repo",
                  command_name: "plan",
                  actor: "trusted-maintainer",
                  event_type: "issue_comment",
                  item_type: "issue",
                  item_number: "7",
                  comment_id: "42",
                }),
              },
            };
            mockGithub.rest.issues = {
              getComment: vi.fn().mockResolvedValue({
                data: { body: "/plan @user", issue_url: "https://api.github.com/repos/test-owner/test-repo/issues/7" },
              }),
            };

            await testMain();

            expect(mockGithub.rest.repos.getCollaboratorPermissionLevel).toHaveBeenCalledWith({
              owner: "test-owner",
              repo: "test-repo",
              username: "trusted-maintainer",
            });
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "/plan `@user`");
          }),
          it("validates centralized pull request provenance before trusting the propagated actor", async () => {
            mockContext.actor = "github-actions[bot]";
            mockContext.eventName = "workflow_dispatch";
            mockContext.payload = {
              inputs: {
                aw_context: JSON.stringify({
                  command_name: "plan",
                  actor: "trusted-maintainer",
                  event_type: "pull_request_review_comment",
                  item_type: "pull_request",
                  item_number: "7",
                  comment_id: "42",
                }),
              },
            };
            mockGithub.rest.pulls = {
              get: vi.fn().mockResolvedValue({
                data: {
                  head: { repo: { full_name: "someone/fork" } },
                  base: { repo: { full_name: "test-owner/test-repo" } },
                },
              }),
              getReviewComment: vi.fn(),
            };

            await testMain();

            expect(mockGithub.rest.pulls.get).toHaveBeenCalledWith({ owner: "test-owner", repo: "test-repo", pull_number: 7 });
            expect(mockGithub.rest.pulls.getReviewComment).not.toHaveBeenCalled();
            expect(mockGithub.rest.repos.getCollaboratorPermissionLevel).toHaveBeenCalledWith({
              owner: "test-owner",
              repo: "test-repo",
              username: "github-actions[bot]",
            });
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "");
          }),
          it.each([
            ["issue_comment", "issue", "issues", "getComment", "issue_url", "https://api.github.com/repos/test-owner/test-repo/issues/8"],
            ["pull_request_review_comment", "pull_request", "pulls", "getReviewComment", "pull_request_url", "https://api.github.com/repos/test-owner/test-repo/pulls/8"],
          ])("rejects a fetched %s from a different item", async (eventType, itemType, apiName, method, urlField, url) => {
            mockContext.eventName = "workflow_dispatch";
            mockContext.payload = { inputs: { aw_context: JSON.stringify({ event_type: eventType, item_type: itemType, item_number: "7", comment_id: "42" }) } };
            mockGithub.rest[apiName] = { [method]: vi.fn().mockResolvedValue({ data: { body: "unrelated comment", [urlField]: url } }) };

            await testMain();

            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "");
          }),
          it("fetches a discussion comment by node ID", async () => {
            mockContext.eventName = "workflow_dispatch";
            mockContext.payload = { inputs: { aw_context: JSON.stringify({ event_type: "discussion_comment", item_type: "discussion", item_number: "7", comment_id: "42", comment_node_id: "DC_42" }) } };
            mockGithub.graphql = vi.fn().mockResolvedValue({ node: { body: "Discussion @user", discussion: { number: 7, repository: { nameWithOwner: "test-owner/test-repo" } } } });
            await testMain();
            expect(mockGithub.graphql).toHaveBeenCalledWith(expect.stringContaining("... on DiscussionComment"), { id: "DC_42" });
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "Discussion `@user`");
          }),
          it.each([
            ["issues", "issue", "issues", "get", { issue_number: 7 }],
            ["pull_request", "pull_request", "pulls", "get", { pull_number: 7 }],
            ["discussion", "discussion", null, null, null],
          ])("fetches %s body dispatch text", async (eventType, itemType, group, method, expectedArgs) => {
            mockContext.eventName = "workflow_dispatch";
            mockContext.payload = { inputs: { aw_context: JSON.stringify({ event_type: eventType, item_type: itemType, item_number: "7" }) } };
            if (group) {
              mockGithub.rest[group] = { [method]: vi.fn().mockResolvedValue({ data: { title: "Title", body: "Body @user" } }) };
            } else {
              mockGithub.graphql = vi.fn().mockResolvedValue({ repository: { discussion: { title: "Title", body: "Body @user" } } });
            }
            await testMain();
            if (group) expect(mockGithub.rest[group][method]).toHaveBeenCalledWith({ owner: "test-owner", repo: "test-repo", ...expectedArgs });
            else expect(mockGithub.graphql).toHaveBeenCalledWith(expect.stringContaining("discussion(number: $number)"), { owner: "test-owner", repo: "test-repo", number: 7 });
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "Title\n\nBody `@user`");
          }),
          it.each([
            ['{"event_type":"issue_comment","comment_id":"not-an-id"}'],
            ['{"repo":"elsewhere/repo","event_type":"issue_comment","comment_id":"42"}'],
            ['{"event_type":"unknown","comment_id":"42","item_type":"issue","item_number":"7"}'],
            ["not json"],
          ])("ignores untrusted or unsupported aw_context %s", async awContext => {
            mockContext.eventName = "workflow_dispatch";
            mockContext.payload = { inputs: { aw_context: awContext } };
            mockGithub.rest.issues = { getComment: vi.fn(), get: vi.fn() };
            await testMain();
            expect(mockGithub.rest.issues.getComment).not.toHaveBeenCalled();
            expect(mockGithub.rest.issues.get).not.toHaveBeenCalled();
            expect(mockCore.setOutput).toHaveBeenCalledWith("text", "");
          }),
          it("should neutralize all mentions in workflow_dispatch with release_url", async () => {
            ((mockContext.actor = "dispatchActor"),
              (mockContext.eventName = "workflow_dispatch"),
              (mockContext.payload = { inputs: { release_url: "https://github.com/test-owner/test-repo/releases/tag/v1.0.0" } }),
              (mockGithub.rest.repos.getReleaseByTag = vi.fn().mockResolvedValue({ data: { name: "v1.0.0", body: "Release notes mentioning @dispatchActor", author: { login: "releaseAuthor" } } })),
              await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            expect(outputCall[1]).toContain("`@dispatchActor`");
          }),
          it("should neutralize bot authors like any other mention", async () => {
            ((mockContext.eventName = "issues"), (mockContext.payload = { issue: { title: "Test @botUser", body: "Body mentioning @botUser", user: { login: "botUser", type: "Bot" } } }), await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            expect(outputCall[1]).toContain("`@botUser`");
          }),
          it("should neutralize all mentions including team members", async () => {
            ((mockContext.eventName = "issues"),
              (mockContext.payload = { issue: { title: "Test @team-member-1 and @team-member-2", body: "Body mentioning @team-member-1 and @team-member-2", user: { login: "issueAuthor" } } }),
              await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            (expect(outputCall[1]).toContain("`@team-member-1`"), expect(outputCall[1]).toContain("`@team-member-2`"));
          }),
          it("should neutralize bot team members like any other mention", async () => {
            ((mockContext.eventName = "issues"), (mockContext.payload = { issue: { title: "Test @dependabot", body: "Body mentioning @dependabot", user: { login: "issueAuthor" } } }), await testMain());
            const outputCall = mockCore.setOutput.mock.calls[0];
            expect(outputCall[1]).toContain("`@dependabot`");
          }),
          it("should not log allowed mentions (mentions not resolved in compute_text)", async () => {
            ((mockContext.eventName = "issues"), (mockContext.payload = { issue: { title: "Test @team-member-1 and @issueAuthor", body: "Body mentioning @team-member-2", user: { login: "issueAuthor" } } }), await testMain());
            const allowedMentionsLog = mockCore.info.mock.calls.map(call => call[0]).find(msg => msg.includes("Allowed mentions"));
            expect(allowedMentionsLog).toBeUndefined();
          }),
          it("should not log known authors from payload (not tracked in compute_text)", async () => {
            ((mockContext.eventName = "issues"),
              (mockContext.payload = {
                issue: {
                  title: "Test issue",
                  body: "Body with @issueAuthor and @assignee1",
                  user: { login: "issueAuthor" },
                  assignees: [
                    { login: "assignee1", type: "User" },
                    { login: "assignee2", type: "User" },
                  ],
                },
              }),
              await testMain());
            const knownAuthorsLog = mockCore.info.mock.calls.map(call => call[0]).find(msg => msg.includes("Known authors (from payload)"));
            expect(knownAuthorsLog).toBeUndefined();
          }),
          it("should log escaped mentions", async () => {
            ((mockContext.eventName = "issues"), (mockContext.payload = { issue: { title: "Test @unknown-user", body: "Body mentioning @team-member-1", user: { login: "issueAuthor" } } }), await testMain());
            const escapedMentionLogs = mockCore.info.mock.calls.map(call => call[0]).filter(msg => msg.includes("Escaped mention"));
            expect(escapedMentionLogs.length).toBeGreaterThanOrEqual(2);
            const allEscapedMentions = escapedMentionLogs.join(" ");
            (expect(allEscapedMentions).toContain("@unknown-user"), expect(allEscapedMentions).toContain("@team-member-1"));
          }),
          it("should not handle team member fetch (moved to output collector)", async () => {
            ((mockContext.eventName = "issues"),
              (mockContext.payload = { issue: { title: "Test @issueAuthor", body: "Body", user: { login: "issueAuthor" } } }),
              await testMain(),
              expect(mockGithub.rest.repos.listCollaborators).not.toHaveBeenCalled(),
              expect(mockCore.setOutput).toHaveBeenCalledWith("text", expect.any(String)));
          }));
      }));
  }));
