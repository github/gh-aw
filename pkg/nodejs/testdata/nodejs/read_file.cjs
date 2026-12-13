"use strict";

const fs = require("node:fs");
process.stdout.write(fs.readFileSync(process.argv[2], "utf8"));
