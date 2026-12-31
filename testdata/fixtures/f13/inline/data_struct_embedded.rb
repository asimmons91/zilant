# Original synthetic MIT Zilant Inline RBS v1 fixture.
Point = Data.define(:x, :y) do
  attr_reader :z #: Integer
end
Pair = Struct.new(:left, :right)
# @rbs!
# class Embedded
#   def value: () -> Integer
# end
