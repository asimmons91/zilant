# Original synthetic MIT Zilant Inline RBS v1 fixture.
Point = Data.define(:x, :y) do
  attr_reader :z #: Integer
end
Pair = Struct.new(:left, :right, keyword_init: true)
#: String
Triple = Data.define(:a)
# @rbs!
# class Embedded
#   def value: () -> Integer
# end
