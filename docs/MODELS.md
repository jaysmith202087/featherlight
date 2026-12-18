# Models

Featherlight can talk to any Claude model your API key is allowed to use.
This page explains how it picks one and how to change it.

## The default

Unless you choose a model, Featherlight uses the **newest Haiku** model:
Anthropic's fastest and lowest-cost family. On an old laptop with a slow
connection, a fast model makes the biggest difference to how responsive chat
feels, and it keeps API bills small. If your key can't use any Haiku model,
the newest Sonnet is used instead.

Because the default follows the newest Haiku, you get new Haiku releases
automatically. If you pick a model yourself, Featherlight keeps using exactly
that one until you change it.

| Family | Label in the list | Good for |
| --- | --- | --- |
| Haiku | fastest, lowest cost | Everyday questions, short writing, quick explanations. |
| Sonnet | balanced | Longer writing, code, harder reasoning. |
| Opus | most capable, highest cost | The hardest tasks. Costs several times more per reply. |

Prices are on <https://www.anthropic.com/pricing>. Featherlight's cost meter
arrives in a later release.

## Commands

```
featherlight models                 # list models; * marks the one in use
featherlight models --refresh       # fetch the list from Anthropic now
featherlight models use <choice>    # choose a model
featherlight models pick            # choose from a numbered menu
featherlight models reset           # go back to the default
```

`<choice>` can be:

- a number from the list (`featherlight models use 2`);
- a family word, meaning the newest of that family (`haiku`, `sonnet`, `opus`);
- a display name (`"Claude Sonnet 4.5"` or `sonnet 4.5`);
- a full model ID (`claude-sonnet-4-5-20250929`);
- a piece of an ID that only one model has (`sonnet-4-5`).

If a choice matches more than one model, Featherlight lists them and changes
nothing.

`featherlight setup` also offers the list right after it checks your key;
press Enter to keep the default.

## The saved list

The list comes from Anthropic's models endpoint (`GET /v1/models`), which is
free to call. It is saved as `models.json` in the settings folder (see
[CONFIG.md](CONFIG.md)) and fetched again after **7 days**, so most runs make
no extra network call. Use `--refresh` to fetch it sooner, for example when
Anthropic announces a new model.

When the list can't be fetched (no key yet, offline, Anthropic busy):

- the saved list is used, even if it is old, and Featherlight says so;
- with no saved list, a short built-in list (Haiku, Sonnet and Opus 4.5,
  by their aliases) is used;
- `models use` still accepts a full model ID starting with `claude-`, with a
  warning that it couldn't be checked.

If your computer's clock is far ahead (a common sign of a flat CMOS battery
on old laptops), the saved list is treated as out of date rather than trusted
forever.

If the model you chose disappears from Anthropic's list (models are retired
from time to time), `featherlight models` marks it, and you can pick another.

## For developers

- `internal/api`: `Client.ListModels` (pages through `after_id`, stops after
  10 pages so a broken server can't loop forever).
- `internal/models`: tiers, default choice, matching, the cache and `Get`,
  which always returns a usable list plus an error to explain.
- Tests use recorded replies in `internal/api/testdata/models_*.json` and a
  local fake server; CLI tests also install a transport that refuses any
  non-local host, so nothing reaches the real API.
