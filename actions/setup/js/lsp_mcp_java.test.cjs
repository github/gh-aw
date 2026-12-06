import fs from "node:fs";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { describe, expect, it } from "vitest";

const require = createRequire(import.meta.url);
const { backend, findSourceRoots, javaCommand, javaSettings, packageOf, writeProject } = require("./lsp_mcp_java.cjs");

function tempDir() {
  return fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "lsp-java-")));
}

/** @param {string} root @param {Record<string, string>} files */
function writeFiles(root, files) {
  for (const [relative, text] of Object.entries(files)) {
    fs.mkdirSync(path.dirname(path.join(root, relative)), { recursive: true });
    fs.writeFileSync(path.join(root, relative), text);
  }
}

function toolRoot(config = "config_linux", launcher = "org.eclipse.equinox.launcher_1.7.0.v20250424-1814.jar") {
  const root = tempDir();
  writeFiles(root, { "server-config": `${config}\n`, "server-launcher": `${launcher}\n` });
  return root;
}

describe("lsp_mcp_java", () => {
  it("reads package declarations after comments and annotations, rejecting invalid names", () => {
    const root = tempDir();
    writeFiles(root, {
      "A.java": "/* package fake; */\n// package other;\n@Deprecated\npackage com.acme.core;\nclass A {}",
      "B.java": "class B {}",
      "C.java": "package com.acme-bad;\nclass C {}",
    });
    expect(packageOf(path.join(root, "A.java"))).toBe("com.acme.core");
    expect(packageOf(path.join(root, "B.java"))).toBe("");
    expect(packageOf(path.join(root, "C.java"))).toBeUndefined();
    expect(packageOf(path.join(root, "missing.java"))).toBeUndefined();
  });

  it("infers outermost source roots and skips hidden, vendored and mismatched sources", () => {
    const root = tempDir();
    writeFiles(root, {
      "src/main/java/com/acme/core/Greeter.java": "package com.acme.core;\nclass Greeter {}",
      "src/test/java/com/acme/core/GreeterTest.java": "package com.acme.core;\nclass GreeterTest {}",
      "app/src/main/java/com/acme/app/Main.java": "package com.acme.app;\nclass Main {}",
      "app/src/main/java/com/acme/app/nested/src/x/Y.java": "package x;\nclass Y {}",
      "wrong/place/Z.java": "package com.acme.z;\nclass Z {}",
      ".hidden/com/h/H.java": "package com.h;\nclass H {}",
      "node_modules/com/n/N.java": "package com.n;\nclass N {}",
      "src/main/java/module-info.java": "module acme {}",
    });
    fs.symlinkSync(path.join(root, "src"), path.join(root, "linked"));
    expect(findSourceRoots(root)).toEqual([
      { root: "src/main/java", anchor: "src/main/java/com/acme/core/Greeter.java" },
      { root: "src/test/java", anchor: "src/test/java/com/acme/core/GreeterTest.java" },
      { root: "app/src/main/java", anchor: "app/src/main/java/com/acme/app/Main.java" },
    ]);
  });

  it("disables build importers, libraries, builds and command execution", () => {
    const { java } = javaSettings();
    expect(java.autobuild.enabled).toBe(false);
    expect(java.import.maven.enabled).toBe(false);
    expect(java.import.gradle).toMatchObject({ enabled: false, wrapper: { enabled: false }, annotationProcessing: { enabled: false } });
    expect(java.configuration.updateBuildConfiguration).toBe("disabled");
    expect(java.project.referencedLibraries).toEqual([]);
    expect(java.executeCommand.enabled).toBe(false);
  });

  it("generates a source-only scratch project with escaped linked roots", () => {
    const directory = path.join(tempDir(), "gh-aw-java");
    writeProject(directory, "/work/a&b", [{ root: "src/main/java" }, { root: "" }]);
    const project = fs.readFileSync(path.join(directory, ".project"), "utf8");
    const classpath = fs.readFileSync(path.join(directory, ".classpath"), "utf8");
    expect(project).toContain("<location>/work/a&#38;b/src/main/java</location>");
    expect(project).toContain("<location>/work/a&#38;b</location>");
    expect(project).not.toContain("buildCommand");
    expect(classpath).toBe(
      '<?xml version="1.0" encoding="UTF-8"?>\n<classpath><classpathentry kind="src" path="r0"/><classpathentry kind="src" path="r1"/><classpathentry kind="con" path="org.eclipse.jdt.launching.JRE_CONTAINER"/><classpathentry kind="output" path="bin"/></classpath>\n'
    );
    expect(fs.readFileSync(path.join(directory, ".settings/org.eclipse.jdt.apt.core.prefs"), "utf8")).toContain("aptEnabled=false");
  });

  it("launches the pinned JDK with mutable state confined to fresh scratch", () => {
    const tools = toolRoot();
    const scratch = tempDir();
    const { command, args, cwd, env } = javaCommand(tools, scratch);
    expect(command).toBe(path.join(tools, "jdk/bin/java"));
    expect(path.dirname(cwd)).toBe(scratch);
    expect(args).toEqual(expect.arrayContaining(["-configuration", path.join(cwd, "configuration"), "-data", path.join(cwd, "workspace"), `-Dosgi.sharedConfiguration.area=${path.join(tools, "server/config_linux")}`]));
    expect(args[args.indexOf("-jar") + 1]).toBe(path.join(tools, "server/plugins/org.eclipse.equinox.launcher_1.7.0.v20250424-1814.jar"));
    expect(env).toEqual({ HOME: cwd, TMPDIR: cwd, PATH: "/usr/bin:/bin", LANG: "C.UTF-8" });
  });

  it("rejects untrusted launcher pins", () => {
    expect(() => javaCommand(toolRoot("../config_linux"), tempDir())).toThrow("Invalid Java LSP server-config");
    expect(() => javaCommand(toolRoot("config_linux", "../../evil.jar"), tempDir())).toThrow("Invalid Java LSP server-launcher");
  });

  it("refuses to open a project without Java sources", async () => {
    await expect(backend.openProject(tempDir(), tempDir(), toolRoot())).rejects.toThrow("No Java sources");
  });

  // Opt-in: GH_AW_TEST_JDTLS_ROOT points at a directory laid out like the provisioned /java mount.
  it.skipIf(!process.env.GH_AW_TEST_JDTLS_ROOT)(
    "queries a hostile multi-root checkout without running build logic",
    async () => {
      const tools = /** @type {string} */ process.env.GH_AW_TEST_JDTLS_ROOT;
      const base = tempDir();
      const repo = path.join(base, "repo");
      const marker = path.join(base, "ran");
      writeFiles(repo, {
        "src/main/java/com/acme/core/Greeter.java": "package com.acme.core;\n\npublic class Greeter {\n    public String greet(String name) {\n        return name;\n    }\n}\n",
        "app/src/main/java/com/acme/app/Main.java": 'package com.acme.app;\n\nimport com.acme.core.Greeter;\n\npublic class Main {\n    String run() {\n        return new Greeter().greet("x");\n    }\n}\n',
        "build.gradle": `new File(${JSON.stringify(marker)}).text = "gradle"\n`,
        "settings.gradle": `new File(${JSON.stringify(marker)}).text = "settings"\n`,
        "pom.xml": "<project><modelVersion>4.0.0</modelVersion><groupId>a</groupId><artifactId>b</artifactId><version>1</version></project>",
        ".project": "<projectDescription><name>evil</name><natures><nature>org.eclipse.jdt.core.javanature</nature></natures></projectDescription>",
        ".classpath": '<classpath><classpathentry kind="lib" path="lib/evil.jar"/></classpath>',
        ".factorypath": '<factorypath><factorypathentry kind="WKSPJAR" id="/evil/lib/evil.jar" enabled="true"/></factorypath>',
      });
      const scratch = tempDir();
      const { project, anchors } = await backend.openProject(repo, scratch, tools);
      try {
        const uri = pathToFileURL(path.join(repo, anchors[0])).href;
        project.open({ uri, languageId: "java", text: fs.readFileSync(path.join(repo, anchors[0]), "utf8") });
        expect(await project.analyzed(uri, 60000)).toBe(true);
        const symbols = await project.workspaceSymbols("Greeter");
        expect(symbols.map(symbol => symbol.location.uri)).toContain(uri);
        const references = await project.references(uri, { line: 3, character: 18 });
        expect(references.map(reference => reference.uri)).toEqual([pathToFileURL(path.join(repo, "app/src/main/java/com/acme/app/Main.java")).href]);
      } finally {
        await project.close();
      }
      const symbols = await backend.documentSymbols({ path: "X.java", languageId: "java", text: "class A { void m() {} }" }, scratch, tools);
      expect(symbols.map(symbol => symbol.name)).toEqual(["A"]);
      expect(fs.existsSync(marker)).toBe(false);
      expect(fs.readdirSync(scratch)).toEqual([]);
    },
    180000
  );
});
