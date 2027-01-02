# Synthetic F18 fixture main (original MIT)
require 'app/a'
require_relative 'helper'
require 'lib/' + 'util'
require 'app/compiled'
require 'app/bom'
require 'app/missing'
require '../escape'
require '/absolute/path'
require 'shaders/demo.hlsl'
require x
Kernel.require 'app/kernel'
if cond
  require 'app/conditional'
end
def loader
  require 'app/method_only'
end
2.times do
  require 'app/block_only'
end
cond && require('app/and_only')
require 'app/Case_Mismatch'
require 'lib/raw.txt'
require 'lib/data.js'
require 'app\separator'
