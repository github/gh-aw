"use strict";

const flag = process.allowedNodeEnvironmentFlags.has("--permission") ? "--permission" : process.allowedNodeEnvironmentFlags.has("--experimental-permission") ? "--experimental-permission" : "";
if (flag) {
  process.stdout.write(flag + "\n");
}
