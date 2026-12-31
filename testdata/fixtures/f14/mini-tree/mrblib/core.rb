class Array
  def each
  end

  alias map each
  alias_method :collect, :each
end

module Enumerable
  def count
  end
end
