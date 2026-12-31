# Syntactic require/require_relative facts (no load-graph resolution in M1).
require 'app/player'
require_relative "app/util"
require('app/extra')
Kernel.require 'app/kernel_require'
path = "app/dynamic"
require path
require_relative "app/#{path}"
