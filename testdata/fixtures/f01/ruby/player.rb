# Original synthetic fixture authored for zilant F01 tests (MIT).
module Demo
  class Player
    attr_reader :x, :y

    def initialize(x:, y:)
      @x = x
      @y = y
    end

    def move(dx:, dy:)
      @x += dx
      @y += dy
    end
  end
end
