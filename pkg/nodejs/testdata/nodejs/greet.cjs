"use strict";

async function greet(request) {
  return { text: `Hello ${request.name}` };
}

async function greetAt(request, host) {
  const now = await host.call("now", {});
  return { text: `Hello ${request.name}, it is ${now}` };
}

module.exports = { greet, greetAt };
