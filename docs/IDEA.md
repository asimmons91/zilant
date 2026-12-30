# Zilant

## Summary

A developer toolkit for building games in DragonRuby. It
follows the ethos of DragonRuby in that the toolkit is
self-contained. We don't assume a user has any Ruby environment
installed. A developer should only need zilant and DragonRuby installed
to get the best DX for building DragonRuby games with a toolkit that
provides sensible defaults.

### Features

- Easy to install
  - ships as a standalone binary, no need to set up a full Ruby environment
    to get good DX for developing DragonRuby games.

- LSP Server
  - LSP tailored to DragonRuby's flavor of mRuby
  - Autocomplete for DragonRuby's API across all tiers
  - Support for RBS and RBS inline for better dev authored Ruby files
  - Provides autocomplete and LSP features for DragonRuby config
    files including known keys & values for cvars.txt and metadata.txt files
  - Provides autocomplete and other LSP features for DragonRuby HLSL shader
    files
  - Understands DragonRuby game directory layout and can provides autocomplete
    and LSP features for asset file paths like sprites, audio, etc.

- Linter
  - Lint game code for general Ruby best practices and DragonRuby
    specific best practices
    - eg. Warn on Pro API usage when project is using indie tier
  - Integrates with LSP/editor to provide feedback, quick fixes,
    and autofix linting errors

- Formatter
  - A prettier-inspired formatter with minimal options to provide help
    make sure game code is consistent and readable
