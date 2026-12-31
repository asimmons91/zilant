class Array
  def each
  end

  alias map each
  alias_method :collect, :each
  alias_method(:choose, :each)
  alias_method(:duo, :pair)
end

module Enumerable
  def count
  end
end
