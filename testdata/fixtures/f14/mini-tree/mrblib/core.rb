class Array
  attr_reader :marker
  attr_writer :writer
  attr_accessor :both

  SAMPLE = 1

  def each
  end

  alias map each
  alias_method :collect, :each
  alias_method(:choose, :each)
  alias_method(:duo, :pair)
end

EnumerableConst = 2

module Enumerable
  NONE = 0

  def count
  end
end
