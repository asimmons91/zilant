# Lint rule reference (metadata placeholder)

F17 registers the 12 configurable provider-`lint` starter rules in canonical
metadata so the catalog, configuration validation, CLI filters, and SARIF rule
metadata are additive and stable. Rule implementations, detailed examples,
counterexamples, options, and fix behavior are owned by F27/F28 and will expand
these sections without changing rule IDs or defaults.

## correctness/duplicate-hash-key

Reports duplicate literal keys in the same Ruby hash literal. Default `error`,
preset `recommended`, safe conditional fix (F28).

## correctness/duplicate-method-definition

Reports duplicate method definitions in the same scope. Default `warning`,
preset `recommended`, no fix (F28; F05 baseline severity corrected from
`error` to `warning` with provenance).

## correctness/unreachable-code

Reports statements that cannot execute after an unconditional terminator.
Default `warning`, preset `recommended`, no fix (F28).

## correctness/unused-local

Reports local variables that are assigned but never read. Default `warning`,
preset `recommended`, no fix; options `ignore-underscore-prefix` default `true`,
`allow-names` string-list default `[]`.

## correctness/unused-parameter

Reports method or block parameters that are never read. Default `warning`,
preset `none` (opt-in), no fix; options `ignore-underscore-prefix` default
`true`, `allow-names` string-list default `[]`.

## dragonruby/deprecated-api

Reports use of an API deprecated for the exact engine profile. Default
`warning`, preset `recommended`, unsafe conditional replacement fix only when
authoritative metadata proves compatible replacement shape (F28).

## dragonruby/tier-restricted-api

Reports API use denied for the resolved license tier. Default `warning`, preset
`recommended`, no fix; only known tier + definitive denied availability emits.

## dragonruby/removed-api

Reports use of an API removed in the exact engine profile. Default `error`,
preset `recommended`, no fix (F28).

## dragonruby/invalid-arity

Reports statically provable arity violations for authoritative closed API
contracts. Default `error`, preset `recommended`, no fix (F28).

## dragonruby/unknown-argument-key

Reports unknown static argument keys for closed authoritative API schemas.
Default `warning`, preset `recommended`, no fix (F28).

## dragonruby/invalid-enum-value

Reports static argument values outside a closed authoritative enum or range.
Default `warning`, preset `recommended`, no fix (F28).

## mruby/missing-stdlib-api

Reports CRuby standard-library APIs absent from the target mRuby profile.
Default `error`, preset `recommended`, no fix; only definitive absent joins emit
(F28).
