# Synthetic F19 fixture (original MIT).
require 'app/helper'
require_relative 'compiled'
require 'app/missing'

if Game::Helper
  require_relative 'conditional'
end

module Game
  class Runner < Base
    include Movable
    extend Helpers
    prepend Logging
    attr_reader :name, :title
    attr_accessor :hp
    MAX_HP = 100
    CONST_ALIAS = MAX_HP
    DEFAULT_NAME = "hero"

    def initialize(name)
      @name = name
    end

    def run
      helper = Helper.new
      helper.work
      outputs[:scene] = []
      outputs[:scene] << 1
      args.outputs[:scene] << 2
      args.outputs[:ui] = []
      outputs[:scene]
      outputs["not-symbol"]
      dynamic = :dyn
      outputs[dynamic]
      outputs[:scene, :extra]
      DR.read_file("data.txt")
      Game::Helper.build
      Helper.new
      Missing.call
    end
  end
end

class Reopened
  def first; 1; end
end
