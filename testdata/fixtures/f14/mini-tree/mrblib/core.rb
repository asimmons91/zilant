class Array
  attr_reader :marker
  attr_writer :writer
  attr_accessor :both
  attr_reader :commented_reader # trailing comment
  attr_accessor :commented_both, :commented_other # trailing list comment

  SAMPLE = 1

  class << self
    attr_reader :single_reader
    attr_accessor :single_both

    def shared
    end

    alias other shared
  end

  def shared
  end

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
