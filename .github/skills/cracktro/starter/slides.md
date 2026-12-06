# Cracktro slide list

Ordered slides of this deck, linked by stable Id (`#<id>`), never by position. Format: one `###` section
`<Heading> {#<id>}` per slide, then `####` fields Notes (optional: `illustrative`), Summary, Keywords, Captions,
Visualization (optional, agent-only: `key: value` lines classifying the drawn visualization; see the skill's
`visual-language.md`).
Band headers are generated from `BANDS` in deck.js; list them too, with a Summary starting `Band header (<band>):`.
This starter is a tutorial about the deck itself: replace its sections together with the slides in deck.js.

### %TITLE% {#title}

#### Summary

The title and install prompt for a starter deck that opens with a visual showcase, then teaches the controls and skill.

#### Keywords

cracktro, tutorial, starter, getting started, keyboard, demo scene

#### Captions

- Welcome to Cracktro.
- Install the skill, then ask it to build a deck for this repo.

### Features {#features}

#### Summary

Band header (Features): animated illustrations, moving diagrams, interactive scenes and synthetic data.

#### Keywords

features, showcase, stage, visuals, diagrams, interaction, data, demo

#### Captions

- First, a glimpse of the stage in action.
- Animated worlds, moving diagrams and interactive stories.

### Layers around a workflow {#feature-stage}

#### Notes

illustrative

#### Summary

An illustrative workflow sits at the center of layered, moving rings.

#### Keywords

opening, orbit, rings, workflow, security, motion, illustration

#### Captions

- What sits at the center of these rings?
- An illustrative workflow, surrounded by layers of checks.
- It is a visual model, not a security assessment.

### A hand-off in motion {#feature-sound-and-skins}

#### Notes

illustrative

#### Summary

An illustrative hand-off branches a scheduled run into agent tasks before a maintainer reviews the results.

#### Keywords

flow, swimlane, hand-off, agent, trigger, review, branching, animated signal

#### Captions

- What happens after a scheduled run starts?
- This illustrative flow branches into agent tasks, then returns to a maintainer for review.

### An agent is a loop {#feature-interaction}

#### Notes

illustrative

#### Summary

Three presenter-controlled reveals show an illustrative agent loop.

#### Keywords

reveal, steps, interaction, ArrowRight, pacing, loop, simulation

#### Captions

- What happens inside an agent loop?
- Step through this illustrative run: ask, run a tool, and respond.

### One slow run stands out {#feature-data-story}

#### Notes

illustrative

#### Summary

A stepped synthetic chart compares eight run durations with an illustrative guide, median and outlier.

#### Keywords

chart, bars, data story, median, threshold, outlier, illustration, synthetic

#### Captions

- Can a few numbers reveal an outlier?
- In this synthetic example, the slowest run takes fourteen minutes, six above the fictional guide.

### Same runs, three drawings {#feature-visual-concepts}

#### Notes

illustrative

#### Summary

One synthetic dataset morphs through three visualization concepts, a bar chart, a strip plot and a unit chart, each answering a different question, and the slide's recorded Visualization field.

#### Keywords

visualization, encoding, bar chart, strip plot, unit chart, morph, analytical intent, comparison, distribution, part-to-whole, visual-language, synthetic

#### Captions

- Same eight runs, three different drawings.
- Bars compare runs, a strip shows the gap, units show the cost.
- Pick the drawing that answers your question.

#### Visualization

slide-type: data
analytical-intent: comparison, distribution, part-to-whole
narrative-pattern: transformation
techniques: bar-chart, strip-plot, unit-chart
composition: sequential
animation: morph
devices: annotation, direct-labels, reference-line
continuity: redraws the eight runs of #feature-data-story to compare encodings

### Meet the crew {#feature-crew}

#### Notes

illustrative

#### Summary

An illustrative crew of maintainers, community contributors and agents, drawn as mascots and engine bubbles, with a maintainer directing the agents and ring colours keying what each one works on.

#### Keywords

crew, teams, aw.crew, people, mascots, maintainers, community, contributors, agents, engines, host, legend, rings, bubbles

#### Captions

- Who builds a project like this? Meet the crew.
- Maintainers and community contributors work side by side with agents.
- A maintainer directs the agents and reviews their work.

### Build with the skill {#build-with-the-skill}

#### Summary

Band header (Build with the skill): prompting the agent skill to write slides, voices, themes and sound, then publishing.

#### Keywords

authoring, agent skill, editing, workflow

#### Captions

- Now let's build a deck.
- Prompts, slide anatomy, the voice, themes, sound and publishing.

### /cracktro skill {#prompt-the-skill}

#### Summary

The /cracktro skill keeps core rules always loaded, pulls slide-pattern and data-story guides on demand and loads its theme, voice and speaker-notes guides only when a task needs them.

#### Keywords

/cracktro, slash command, SKILL.md, reference guides, slide patterns, data stories, lazy loading, theme.md, voice.md, speaker-notes.md

#### Captions

- What should I say to the agent?
- Name the skill, the outcome and the slide id; it loads only the guide the task needs.

### Anatomy of a slide {#anatomy-of-a-slide}

#### Summary

Every slide is one object in deck.js and one section in the slide list, changed together.

#### Keywords

slide object, id, group, notes, summary, keywords, captions, slides.md

#### Captions

- What is a slide, really?
- One object in deck.js that draws it and one section in the slide list that describes it.

### One array, many cards {#data-driven-augmentation}

#### Notes

illustrative

#### Summary

Step through an illustrative array and the cards rendered from each row; measured figures also need a refresh source.

#### Keywords

data-driven, augmentation, arrays, map, code, generated cards, slide patterns, illustrative, refresh

#### Captions

- How does one array become a set of cards?
- Each illustrative row becomes one card; measured figures also need a source and refresh guide.

### Show evidence {#show-evidence}

#### Notes

illustrative

#### Summary

The shared runtime can bundle a source excerpt in a modal, highlight supporting lines, and pause the slide while it is open.

#### Keywords

evidence, source excerpt, pinned permalink, modal, highlight, focus, bundle

#### Captions

- How can a reader check the source behind a slide's claim?
- Add a bundled excerpt and a pinned link. This panel is illustrative, not a live citation.

### How the voice works {#how-the-voice-works}

#### Summary

Recorded clips play only while their caption hash still matches; otherwise a local browser voice reads the captions.

#### Keywords

voice track, text to speech, caption hash, stale clip, speechSynthesis, voice.md

#### Captions

- What stops a recording from saying the wrong thing?
- Each clip carries a hash of its captions, and a changed caption falls back to browser speech.

### Design a theme {#design-a-theme}

#### Summary

Skins are pure data that restyle backgrounds, chrome, type and sound, cycled live with T.

#### Keywords

skin, theme, T key, palette, contrast, tokens, theme.md

#### Captions

- Can the deck match a different room or brand?
- Add a skin with the theme skill, then press T to switch looks live.

### Sound is data {#sound-is-data}

#### Summary

Band music and named in-slide sounds are lists of voice events that the runtime synth plays, muted until M.

#### Keywords

sound, synth, CracktroDeck.synth, voice events, bell, pad, osc, music, mute, M key, techno, techno bed, beat

#### Captions

- Do I have to write audio code to give a slide a sound?
- No: name a sound as a short list of notes, and the runtime synth plays it when the slide calls it.

### Preview and publish {#preview-and-publish}

#### Summary

Discover the deck layout once, scaffold, preview with a static server and publish through the docs pipeline.

#### Keywords

layout, scaffold, local preview, http server, publishing, pull request, screenshot

#### Captions

- How does a deck get from my laptop to the web?
- Preview it as static files, then follow the layout's publishing steps.

### Navigate {#navigate}

#### Summary

Band header (Navigate): moving through bands, steps and columns, and finding any slide by search, map or link.

#### Keywords

navigation, keys, arrows, shortcuts, movement

#### Captions

- First up, how to get around.
- Bands, in-slide steps, columns, search and the slide map.

### Bands, lines and columns {#bands-lines-and-columns}

#### Summary

The deck is a grid: each band starts with a generated header on its own themed background, followed by slides and example columns.

#### Keywords

grid, rows, band header, background theme, arrow keys, page down, slide map, structure

#### Captions

- Why does this deck look like a table instead of a line?
- Each band has a generated header with its own background; the right arrow walks it, the down arrow opens the next band, and some slides have examples below.

### Steps before slides {#steps-before-slides}

#### Summary

The right arrow walks a slide's steps before changing slide, while Command or Alt with an arrow skips straight to the next slide.

#### Keywords

in-slide steps, reveal, onNext, onPrev, skip, space, enter, backspace

#### Captions

- What happens when a slide reveals its point in pieces?
- The right arrow plays each step first, and Command or Alt with an arrow always skips ahead.

### Columns hold examples {#columns-hold-examples}

#### Summary

A pattern slide can carry worked examples in a column below it, keeping the main line short.

#### Keywords

key, under, examples, column head, down arrow, depth

#### Captions

- Where do the worked examples go?
- In a column under their pattern slide; press the down arrow to reach them.

### You found the example {#column-example}

#### Summary

Example slides sit one level down; kiosk mode skips them and U climbs back to the pattern.

#### Keywords

example slide, under, U key, up arrow, optional depth

#### Captions

- So this is an example slide.
- Right, and U or the up arrow takes you back to the pattern it belongs to.

### Search, map and links {#search-map-and-links}

#### Summary

Find slides by fuzzy search, the slide map, stable id links and tours, never by counting.

#### Keywords

search, slash, Ctrl K, slide map, G key, tour, share link, anchor, embed

#### Captions

- How do I find one slide in a long deck?
- Search with slash, open the map with G, or share a link to its id.

### Present {#present}

#### Summary

Band header (Present): running the deck unattended or live, with captions, voice and pointing tools.

#### Keywords

presenting, booth, live talk, speaker tools

#### Captions

- Next, presenting.
- Kiosk mode, captions and voice, then drawing, zoom and the spotlight.

### Kiosk, captions and voice {#kiosk-captions-and-voice}

#### Summary

Kiosk mode advances the main line on its own, with captions and a voice that falls back to local browser speech.

#### Keywords

kiosk, K key, auto-advance, closed captions, CC, voice, text to speech, presenter view

#### Captions

- Can the deck run a booth screen without me?
- Yes: K starts kiosk mode, C adds captions and V reads them aloud.

### Draw, zoom and spotlight {#draw-zoom-and-spotlight}

#### Summary

Presenter tools draw arrows and boxes, zoom, spotlight and time a break on any slide.

#### Keywords

annotate, ink, arrow, box, magnify, spotlight, break timer, Ctrl 2

#### Captions

- How do I point at something during a talk?
- Press Control and two to draw, Control and one to zoom, or Control and four for a spotlight.

### Slide map and timer {#slide-map-and-timer}

#### Summary

The slide map provides jump tiles, tours and a keyboard manual; the break timer opens from Ctrl+3 or the map.

#### Keywords

slide map, G, tours, design a view, keyboard manual, timer, Ctrl 3, break

#### Captions

- Where can I jump to a slide or pause for a break?
- G opens the map with tours and a keyboard manual; Ctrl+3 opens the timer, also available from the map.

### Make it yours {#make-it-yours}

#### Summary

Replace the tutorial slides with your talk, keeping the engine and rerunning the scaffold to update it.

#### Keywords

next steps, replace, your talk, customize, finale

#### Captions

- So what do I do with this tutorial?
- Replace it with your own talk, one slide and one section at a time.
