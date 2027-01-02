# Synthetic F19 fixture (original MIT).
# rbs_inline: enabled
class InlineClass
  #: (String) -> Integer
  def annotated(value)
    value.length
  end

  #: Integer
  attr_reader :count

  def plain
    1
  end
end

InlinePoint = Data.define(:x, :y)
InlineRecord = Struct.new(:a)
