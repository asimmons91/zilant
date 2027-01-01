# Original synthetic MIT F15 accepted corpus fixture.
class Player
  attr_reader :name

  def initialize(name)
    @name = name
  end

  # @rbs () -> String
  def label
    "Player: #{name}"
  end

  def score
    1
  end

  def untyped_dynamic
    send(:anything, 123)
  end
end

player = Player.new("Ada")
player.label
