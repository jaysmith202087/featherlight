# API test fixtures

Sample Messages API replies used by the tests in this package. They follow the
response and error shapes documented at
https://docs.anthropic.com/en/api/messages and
https://docs.anthropic.com/en/api/errors. Tests serve them from a local
`httptest` server; nothing here calls the live API.

Replace or add fixtures with replies captured from the live API when a
release check runs with a real key (see docs/TESTING.md once it exists).
Strip request IDs and never commit a key.
