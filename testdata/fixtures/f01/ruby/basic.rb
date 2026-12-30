# Original synthetic fixture authored for zilant F01 tests (MIT).
require "app/player.rb"

module Demo
  class Game
    # @rbs args: untyped
    # @rbs return: void
    def tick args
      args.state.player ||= { x: 100, y: 100 }

      args.outputs.sprites << {
        x: args.state.player.x,
        y: args.state.player.y,
        w: 32,
        h: 32,
        path: "sprites/player.png"
      }
    end
  end
end
