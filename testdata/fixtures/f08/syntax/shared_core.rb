# Shared mRuby 3.0 / DragonRuby 7.25 core syntax fixture (original MIT).
class Player < Entity
  include Movable
  CONST = 1
  attr_reader :x, :y

  def initialize(x, y = 0, *rest, speed:, **options, &block)
    @x = x
    @y = y
    @rest = rest
    @speed = speed
    @options = options
    yield self if block
  end

  def update(dt)
    self.x += dt
    return @x if @x > 10
    @x = @x > 0 ? @x : 0
    @x ||= 1
    @x &&= @x + 1
    big = 4294967296
    [big, @x, @y]
  end
end

module Game
  module Constants
    LIMIT = 100
  end
end

player = Player.new(1, 2, 3, speed: 10, color: :red)
player.update(0.5)
